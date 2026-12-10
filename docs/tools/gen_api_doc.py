#!/usr/bin/env python3
"""Generates docs/api-design.html from the sources of truth, so it cannot drift by hand-editing:
GraphQL SDL, *.proto (services, events), the gateway's route tables, the per-service caller allow-lists, the
rate-limit table and the error codes in the handlers. Run: python3 docs/tools/gen_api_doc.py
Never hand-edit the HTML."""
import html
import json
import pathlib
import re
from datetime import date

ROOT = pathlib.Path(__file__).resolve().parents[2]
BE = ROOT / "backend"
GW = BE / "services/gateway"
e = lambda s: html.escape(str(s), quote=True)
TYPES = set()


# ---------- GraphQL SDL ----------
def parse_sdl():
    """-> {name: {kind, desc, fields:[(name,args,type,desc)], values:[(name,desc)]}}, `extend type` merged."""
    defs = {}
    for f in sorted((GW / "graph/schema").glob("*.graphqls")):
        text = re.sub(r"(?m)^\s*#.*$", "", f.read_text())
        pat = r'(?ms)^(?:"""(.*?)"""\s*|"((?:[^"\\]|\\.)*)"\s*)?(?:extend\s+)?(type|enum|input|scalar)\s+(\w+)[^{\n]*?(?:\{(.*?)^\})?\s*$'
        for m in re.finditer(pat, text):
            desc = (m.group(1) or m.group(2) or "").strip().replace('\\"', '"')
            kind, name, body = m.group(3), m.group(4), m.group(5) or ""
            d = defs.setdefault(name, {"kind": kind, "desc": "", "fields": [], "values": []})
            d["desc"] = d["desc"] or desc
            pending = ""
            for line in body.split("\n"):
                s = line.strip()
                if not s:
                    continue
                q = re.match(r'^"""(.*)"""$|^"((?:[^"\\]|\\.)*)"$', s)
                if q:
                    pending = (q.group(1) or q.group(2) or "").replace('\\"', '"')
                    continue
                if kind == "enum":
                    d["values"].append((s, pending))
                else:
                    fm = re.match(r"^(\w+)(?:\((.*)\))?\s*:\s*(.+?)(?:\s*=.*)?$", s)
                    if fm:
                        d["fields"].append((fm.group(1), fm.group(2) or "", fm.group(3), pending))
                pending = ""
    return defs


def rate_limits():
    t = (GW / "internal/ratelimit/ratelimit.go").read_text()
    out = {}
    for n, v, unit, burst in re.findall(r'"(\w+)":\s*\{Every:\s*(\d+)\s*\*\s*time\.(\w+),\s*Burst:\s*(\d+)\}', t):
        sec = int(v) * {"Millisecond": 0.001, "Second": 1}[unit]
        out[n] = (f"{1 / sec:g}/s" if sec <= 1 else f"1 lần/{sec:g}s") + f" · burst {burst}"
    for n in re.findall(r'"(\w+)":\s*mutation', t):
        out[n] = "1/s · burst 10"
    return out


# ---------- proto ----------
def parse_protos():
    svcs = []
    for f in sorted((BE / "libs/proto").glob("*/v1/*.proto")):
        text = f.read_text()
        for m in re.finditer(r"(?ms)((?:^//.*\n)*)^service (\w+) \{(.*?)^\}", text):
            rpcs = []
            for r in re.finditer(r"(?m)((?:^\s*//.*\n)*)^\s*rpc (\w+)\((\w+)\) returns \((\w+)\)", m.group(3)):
                c = " ".join(x.strip().lstrip("/").strip() for x in r.group(1).strip().split("\n") if x.strip())
                rpcs.append((r.group(2), r.group(3), r.group(4), c))
            svcs.append({"name": m.group(2), "file": str(f.relative_to(BE / "libs/proto")), "rpcs": rpcs})
    return svcs


def allow_lists():
    """{(Service, Rpc): [callers]} from every service's `var Allow = map[string][]string{...}`."""
    out = {}
    for f in BE.glob("services/*/internal/**/*.go"):
        t = f.read_text()
        if not re.search(r"\bAllow = (?:map\[string\]\[\]string|authn\.Allow)\{", t):
            continue
        for svc, rpc, callers in re.findall(r"v1connect\.(\w+Service)(\w+)Procedure:\s*\{([^}]*)\}", t):
            out[(svc, rpc)] = [c.strip().strip('"') for c in callers.split(",") if c.strip()]
    return out


def events():
    subj = {"OrderCreated": "order.created", "OrderConfirmed": "order.confirmed", "OrderCancelled": "order.cancelled", "OrderReturned": "order.returned", "OrderDelivered": "order.delivered",
            "FlashSaleEnded": "order.flash_sale_ended", "PaymentSucceeded": "payment.succeeded", "PaymentFailed": "payment.failed",
            "PaymentRefunded": "payment.refunded", "UserDeleted": "user.deleted", "RoleRevoked": "user.role_revoked",
            "ConsentChanged": "consent.changed", "PriceChanged": "catalog.price_changed", "WishlistChanged": "cart.wishlist_changed"}
    out = []
    for f in sorted((BE / "libs/proto/events").glob("*/v1/*.proto")):
        for m in re.finditer(r"(?ms)^message (\w+) \{(.*?)^\}", f.read_text()):
            fields = re.findall(r"(?m)^\s*(?:repeated\s+|optional\s+)?([\w.]+)\s+(\w+)\s*=\s*\d+;", m.group(2))
            out.append((subj.get(m.group(1), "?"), m.group(1), f.parent.parent.name, fields))
    # The mapping above is by hand: check it both ways against the subjects the services really publish.
    emitted = set()
    for f in BE.glob("services/*/internal/**/*.go"):
        t = f.read_text()
        if not f.name.endswith("_test.go") and "outbox.Append(" in t:
            emitted |= set(re.findall(r'"((?:order|payment|user|consent|catalog|content|cart)\.[a-z_]+)"', t))
    if set(subj.values()) != emitted:
        raise SystemExit(f"event subjects out of step with outbox.Append: no message {sorted(emitted - set(subj.values()))}, "
                         f"never published {sorted(set(subj.values()) - emitted)}")
    return sorted(out)


# ---------- REST ----------
def staff_routes():
    d = GW / "internal/staffapi"
    consts = {}
    for f in d.glob("*.go"):
        consts.update(dict(re.findall(r'(\w+Route)\s*=\s*"([^"]+)"', f.read_text())))
    routes = []
    for f in sorted(d.glob("*.go")):
        if f.name.endswith("_test.go"):
            continue
        for p in re.split(r"(?=mux\.Handle\()", f.read_text())[1:]:
            m = re.match(r'mux\.Handle\("(\w+) (/[^"]*)"|mux\.Handle\("(\w+) "\+(\w+)\+"([^"]*)"', p)
            if not m:
                continue
            method = m.group(1) or m.group(3)
            path = m.group(2) or consts.get(m.group(4), "?") + m.group(5)
            guard = re.search(r",\s*(read|write|step)\(", p) or re.search(r"\b(require)\(", p)
            rpc = re.search(r"\*(\w+)v1\.(\w+)Request", p)
            name = rpc.group(2) if rpc else (re.search(r"h\.(?:catalog|promo|content|orders)\.(\w+)", p) or [None, ""])[1]
            routes.append((path, method, guard.group(1) if guard else "?", name))
    # staffadmin.go registers these in loops over a map: the literal ends at the prefix, so name the suffixes here.
    loops = {"/admin/api/v1/staff/": [("roles/grant", "GrantRole"), ("roles/revoke", "RevokeRole"), ("enroll-code", "RequestEnrollCode")],
             "/admin/api/v1/staff/approvals/{id}/": [("approve", "ApproveAdminAction"), ("reject", "RejectAdminAction")]}
    out = []
    for path, method, g, rpc in routes:
        if "/auth/" in path:
            continue
        for suffix, name in loops.get(path, [(None, rpc)]):
            out.append((path + (suffix or ""), method, g, name))
    return out


def error_codes():
    codes = {}
    st = {"StatusBadRequest": 400, "StatusUnauthorized": 401, "StatusForbidden": 403, "StatusNotFound": 404, "StatusConflict": 409, "StatusGone": 410,
          "StatusRequestEntityTooLarge": 413, "StatusUnsupportedMediaType": 415, "StatusTooManyRequests": 429, "StatusServiceUnavailable": 503}
    for f in list((GW / "internal").glob("*/*.go")) + list((GW / "cmd/server").glob("*.go")):
        if f.name.endswith("_test.go"):
            continue
        for status, code in re.findall(r'(?:rest\.)?[Ff]ail\(w, (http\.Status\w+|\d+), "(\w+)"', f.read_text()):
            codes.setdefault(code, set()).add(st.get(status.replace("http.", ""), status))
    return codes


# ---------- HTML ----------
def table(head, rows, cls=""):
    th = "".join(f"<th>{e(h)}</th>" for h in head)
    tr = "".join("<tr>" + "".join(f"<td>{c}</td>" for c in r) + "</tr>" for r in rows)
    return f'<div class="tw"><table class="{cls}"><thead><tr>{th}</tr></thead><tbody>{tr}</tbody></table></div>'


def badge(t, k=""):
    return f'<span class="b {k or t.lower()}">{e(t)}</span>'


def code(s):
    return f"<code>{e(s)}</code>"


def tlink(t):
    base = re.sub(r"[\[\]!]", "", t)
    return f'<a href="#t-{e(base)}">{e(t)}</a>' if base in TYPES else e(t)


def build():
    global TYPES
    defs = parse_sdl()
    TYPES = {n for n, d in defs.items() if d["kind"] in ("type", "enum", "input")}
    rl = rate_limits()
    docs_n = len(json.loads((GW / "cmd/server/documents.json").read_text()))
    svcs, allow, evs = parse_protos(), allow_lists(), events()
    # Every service refuses a procedure without an entry (default deny), so a gap here is a parse miss.
    if gaps := [f'{sv["name"]}.{r[0]}' for sv in svcs for r in sv["rpcs"] if (sv["name"], r[0]) not in allow]:
        raise SystemExit(f"RPCs with no caller allow-list found: {gaps}")
    sroutes, ecodes = staff_routes(), error_codes()
    q, mu, vf = defs["Query"]["fields"], defs["Mutation"]["fields"], defs["Viewer"]["fields"]

    def gql_rows(fs):
        return [[f"<b>{e(n)}</b>", f"<small>{e(a) or '—'}</small>", tlink(r), e(d[:230] + ("…" if len(d) > 230 else "")), e(rl.get(n, "—"))] for n, a, r, d in fs]

    s = []
    S = s.append
    S('<section id="overview"><h2>1. Tổng quan kiến trúc API</h2>')
    S('<p>Hệ thống có <b>4 kiểu giao tiếp</b>, mỗi kiểu một việc (<code>backend-plan.html</code> §3.1). Mặt ngoài chỉ có một cổng là <b>gateway</b>; bên trong các service nói gRPC và event.</p>')
    S('''<div class="flow"><div class="node ext">Storefront / App mobile<br><small>trình duyệt · cookie</small></div><div class="arr">→</div>
<div class="node edge">Cloudflare + Envoy<br><small>TLS · DDoS · rate limit thô theo IP</small></div><div class="arr">→</div>
<div class="node gw"><b>gateway</b> (BFF)<br><small>GraphQL · REST</small></div><div class="arr">→ gRPC →</div>
<div class="node svc">catalog · user · cart · order · payment · content · notification</div></div>
<div class="flow"><div class="node ext">Admin app<br><small>passkey</small></div><div class="arr">→</div><div class="node edge">Envoy <code>/admin</code></div><div class="arr">→</div>
<div class="node gw">gateway <b>staff-api</b><br><small>listener riêng · REST</small></div><div class="arr">→ gRPC →</div><div class="node svc">*.AdminService</div></div>
<div class="flow"><div class="node svc">service</div><div class="arr">→ outbox →</div><div class="node edge">NATS JetStream</div><div class="arr">→</div><div class="node svc">service khác</div>
<div class="arr">·</div><div class="node ext">trình duyệt</div><div class="arr">→ sendBeacon →</div><div class="node svc">tracking → Kafka → AI (bên khác)</div></div>''')
    S(table(["Kiểu", "Dùng cho", "Ai gọi ai", "Đặc tả (nguồn sự thật)", "Trạng thái"], [
        [badge("GraphQL", "gql"), "Đọc/ghi dữ liệu nghiệp vụ mà màn hình cần (catalog, giỏ, đơn, tài khoản, bài viết)", "client → gateway <code>POST /api/graphql</code>", "<code>gateway/graph/schema/*.graphqls</code>", "✅ schema-first, có kiểm breaking"],
        [badge("REST", "rest"), "Việc REST làm tốt hơn: đăng nhập OTP/cookie, webhook thanh toán, tải file, CSP report; toàn bộ API quản trị", "client/bên thứ ba → gateway", "<i>chưa có OpenAPI</i>", "⚠️ thiếu đặc tả máy đọc"],
        [badge("gRPC", "grpc"), "Giao tiếp nội bộ giữa các service (Connect, h2c)", "gateway/service → service", "<code>backend/libs/proto/*/v1/*.proto</code>", "✅ buf lint + breaking"],
        [badge("Event", "evt"), "Việc bất đồng bộ giữa service (NATS JetStream); hành vi người dùng (Kafka)", "service → service", "<code>proto/events/*</code> + <code>database-design.html</code> §8-9", "⚠️ chưa có AsyncAPI"],
    ]))
    S("</section>")

    S('<section id="conventions"><h2>2. Quy ước chung</h2><div class="grid">')
    conv = [
        ("Xác thực khách", "JWT EdDSA 15 phút trong cookie <code>__Host-access</code> (HttpOnly). Refresh token xoay vòng <code>__Secure-refresh</code> (Path <code>/api/v1/auth</code>); dùng lại token cũ thu hồi cả họ phiên (cap 90 ngày). Gateway tự verify bằng JWKS của <code>user</code>, không gọi <code>user</code> mỗi request."),
        ("Xác thực nhân viên", "Chỉ passkey (WebAuthn, UV bắt buộc), không OTP lúc đăng nhập. Token <code>aud=admin</code>, sống 5 phút, bộ khoá riêng; phiên admin ở cache (rảnh 30 phút, tối đa 8 giờ). Mỗi lời gọi admin hỏi lại <code>user.AuthorizeStaff</code> (phiên sống + vai trò trong Postgres)."),
        ("CSRF", "Mutation từ trình duyệt cần header <code>X-CSRF-Token</code> = cookie <code>__Host-csrf</code> (HMAC, gắn <code>sid</code>). Thiếu/sai → 403 <code>FORBIDDEN</code>, <code>reason: CSRF</code>. REST refresh/logout dùng kiểm <code>Sec-Fetch-Site</code>."),
        ("Idempotency", "<code>createOrder</code> bắt buộc header <code>Idempotency-Key</code> (UUID), lưu 24 giờ; trùng key → trả kết quả cũ; đang xử lý → <code>IDEMPOTENCY_IN_PROGRESS</code>; khác nội dung → <code>IDEMPOTENCY_KEY_REUSED</code>. Ghi admin dùng <code>version</code> (optimistic lock)."),
        ("Phân trang", "Cursor theo chuẩn Connection (<code>first</code>, <code>after</code>, <code>nodes</code>, <code>pageInfo{hasNextPage endCursor}</code>), không OFFSET, không <code>totalCount</code>. REST admin dùng <code>pageToken</code>."),
        ("Phiên bản", "GraphQL <b>không</b> dùng <code>/v1</code>: thêm field, đánh <code>@deprecated</code>, chỉ xoá khi hết client dùng. REST: <code>/api/v1/…</code>, <code>/admin/api/v1/…</code>. gRPC: package <code>x.v1</code>."),
        ("Giới hạn query", f"Trusted documents: ngoài môi trường dev chỉ chạy <b>{docs_n} document</b> đã đăng ký (hash SHA-256). Complexity ≤ 3000, độ sâu ≤ 10, vài mutation mỗi document, body có trần. Rate limit theo root field + client (bảng mục 3)."),
        ("Độ bền", "Mỗi client gọi service có circuit breaker + bulkhead và deadline; SSR gọi gateway qua mạng nội bộ; phản hồi gateway <b>không bao giờ</b> được CDN cache."),
    ]
    for t, b in conv:
        S(f'<div class="card"><h4>{t}</h4><p>{b}</p></div>')
    S("</div><h3>Định dạng response</h3>")
    S('<div class="two"><div><h4>REST — envelope</h4><pre>{ "success": true,\n  "data": { … },\n  "error": null,\n  "meta": null }\n\n// lỗi\n{ "success": false, "data": null,\n  "error": { "code": "RATE_LIMITED",\n             "message": "…cố định, không lặp input…" } }</pre></div>')
    S('<div><h4>GraphQL — hai loại lỗi</h4><pre>// Lỗi nghiệp vụ: DỮ LIỆU trong payload\n{ "data": { "addToCart": {\n    "cart": { … },\n    "userErrors": [{ "code": "PRICE_CHANGED",\n                     "currentPrice": 285000 }] } } }\n\n// Lỗi kỹ thuật: mảng errors\n{ "errors": [{ "extensions": {\n    "code": "UNAUTHENTICATED",\n    "reason": "TOKEN_EXPIRED" } }] }</pre></div></div>')
    S('<p class="note"><b>Ranh giới (áp từ 2026-12-09):</b> mọi mutation trả <code>…Payload { …, userErrors }</code>. Vào <code>userErrors</code> là điều người dùng sửa được bằng cách hỏi lại (giá đổi, hết hàng, hết lượt, sai OTP, bản ghi của chính họ đã bị xoá). Vào <code>errors[]</code> là điều client không sửa được: chưa đăng nhập, CSRF, input sai luật (client phải kiểm trước), id catalog chưa từng hợp lệ, rate limit, sự cố hệ thống. Ngoại lệ có chủ ý: <code>mergeCart</code> báo từng dòng trong <code>notes</code>.</p></section>')

    S('<section id="graphql"><h2>3. GraphQL — <code>POST /api/graphql</code></h2>')
    S('<p>Một endpoint, schema-first. Dùng ô tìm kiếm phía trên để lọc theo tên field. Cột <i>Rate limit</i> là bucket theo <b>root field × địa chỉ client</b> trong cache dùng chung; field chưa liệt kê dùng bucket chặt 2/s · burst 20.</p>')
    S("<h3>3.1 Query (root)</h3>")
    S(table(["Field", "Tham số", "Trả về", "Mô tả", "Rate limit"], gql_rows(q), "searchable"))
    S("<h3>3.2 <code>viewer</code> — dữ liệu của người đang đăng nhập</h3><p>Không đăng nhập trả <code>null</code>. Chỉ chọn <code>id</code> thì không gọi service nào; chọn field hồ sơ mới gọi <code>user</code> một lần.</p>")
    S(table(["Field", "Tham số", "Trả về", "Mô tả", "Rate limit"], gql_rows(vf), "searchable"))
    S("<h3>3.3 Mutation</h3>")
    S(table(["Field", "Tham số", "Trả về", "Mô tả", "Rate limit"], gql_rows(mu), "searchable"))
    S("<h3>3.4 Kiểu dữ liệu</h3><p>Bấm tên kiểu ở các bảng trên để nhảy tới đây.</p>")
    for kind, title in (("type", "Object / Payload"), ("input", "Input"), ("enum", "Enum")):
        S(f"<h4>{title}</h4>")
        for n in sorted(defs):
            d = defs[n]
            if d["kind"] != kind or n in ("Query", "Mutation"):
                continue
            if kind == "enum":
                body = "<ul class='vals'>" + "".join(f"<li><code>{e(v)}</code> {e(ds)}</li>" for v, ds in d["values"]) + "</ul>"
            else:
                rows = [[f"<b>{e(fn)}</b>", f"<small>{e(a)}</small>" if a else "", tlink(ft), e(fd[:200])] for fn, a, ft, fd in d["fields"]]
                body = table(["Field", "Args", "Kiểu", "Mô tả"], rows) if rows else ""
            S(f'<details id="t-{e(n)}" class="ty"><summary><b>{e(n)}</b> <small>{e(d["desc"][:150])}</small></summary>{body}</details>')
    S("</section>")

    S('<section id="rest"><h2>4. REST công khai — <code>/api/v1/*</code></h2>')
    S("<p>Chỉ những việc GraphQL không làm tốt. Mọi endpoint JSON dùng envelope ở mục 2; body có trần 1–4 KiB, <code>Content-Type: application/json</code>, field lạ bị từ chối.</p>")
    S(table(["Method", "Đường dẫn", "Việc", "Bảo vệ", "Ghi chú"], [
        [badge("POST", "post"), code("/api/v1/auth/otp/request"), "Gửi OTP tới số điện thoại", "Captcha · same-origin · limit theo số/giờ/hệ thống ở <code>user</code>", "Không lộ số đã có tài khoản hay chưa"],
        [badge("POST", "post"), code("/api/v1/auth/otp/verify"), "Xác minh OTP, tạo phiên (set cookie access + refresh + csrf)", "same-origin (chống login CSRF) · 5 lần thử/mã", "Bắt buộc <code>termsVersion</code>; sai bản → 400 <code>POLICY_OUTDATED</code>"],
        [badge("POST", "post"), code("/api/v1/auth/refresh"), "Xoay refresh token, cấp access mới", "same-origin · body đúng <code>{}</code>", "Chỉ khi <code>user</code> nói “invalid” mới xoá cookie"],
        [badge("POST", "post"), code("/api/v1/auth/logout"), "Thu hồi phiên, xoá cookie", "same-origin · body <code>{}</code>", "Gọi sau <code>deleteAccount</code> để xoá cookie"],
        [badge("GET", "get"), code("/api/v1/me/export"), "Tải toàn bộ dữ liệu cá nhân (JSON, attachment)", "Đăng nhập · 3 lần/giờ · fail-open nếu cache chết", "Body không bao giờ vào log (Nghị định 13/2023)"],
        [badge("GET", "get"), code("/api/v1/me/staff"), "Gợi ý “người này là nhân viên?” để hiện link admin", "Đăng nhập", "Chỉ là hint, quyền thật do admin app kiểm"],
        [badge("POST", "post"), code("/api/v1/csp-report"), "Nhận báo cáo vi phạm CSP từ trình duyệt", "Limit theo địa chỉ · body ≤ 16 KiB", "Phục vụ cảnh báo spike CSP"],
        [badge("GET", "get"), code("/api/v1/webhooks/vnpay"), "IPN của VNPay (định dạng riêng của họ)", "Chữ ký VNPay · không cookie", "Kết quả vào <code>payment.HandleCallback</code>"],
    ]))
    S("</section>")

    S('<section id="staff"><h2>5. REST quản trị — <code>/admin/api/v1/*</code> (listener <code>staff-api</code>)</h2>')
    S("<p>Listener riêng, hostname riêng, sau Cloudflare Access. Cookie <code>__Host-admin-*</code>, bắt buộc <code>Sec-Fetch-Site: same-origin</code>. Body/response là <b>protojson</b> của message trong <code>*/v1/admin.proto</code> (lowerCamelCase, int64 là chuỗi, enum theo tên): contract chính là proto, và <code>apps/admin/lib/wire.ts</code> kiểm lúc biên dịch.</p>")
    S('<div class="grid"><div class="card"><h4>read</h4><p>Cần cookie admin hợp lệ + <code>AuthorizeStaff</code> + bucket đọc theo phiên.</p></div><div class="card"><h4>write</h4><p>Thêm: JSON bắt buộc, bucket ghi theo phiên, bị chặn khi cờ <code>admin_writes_frozen</code> bật (503 <code>ADMIN_FROZEN</code>).</p></div><div class="card"><h4>step</h4><p>Write + <b>step-up passkey</b> (<code>X-Step-Up</code>): đổi giá, voucher, tồn kho, huỷ đơn…</p></div><div class="card"><h4>admin</h4><p>Quản lý nhân viên/passkey/phiên: <code>user</code> kiểm lại ADMIN trong Postgres + phiên sống mỗi lần; thay đổi nhân viên cần đăng nhập passkey ≤ 15 phút.</p></div></div>')
    S("<h3>5.1 Đăng nhập nhân viên</h3>")
    S(table(["Method", "Đường dẫn", "Việc"], [[badge("POST", "post"), code("/admin/api/v1/auth/" + p), d] for p, d in [
        ("register/begin", "Mã đăng ký passkey (từ lệnh vận hành) → gửi OTP tới số của chính tài khoản"), ("register/finish", "OTP + credential WebAuthn → đăng ký passkey"),
        ("login/begin", "Bắt đầu nghi thức đăng nhập (discoverable, UV)"), ("login/finish", "Hoàn tất, set cookie phiên + access"),
        ("refresh", "Làm mới access token 5 phút (kiểm lại Postgres)"), ("logout", "Thu hồi phiên"),
        ("step-up/begin", "Bắt đầu xác nhận passkey cho thao tác nhạy cảm"), ("step-up/finish", "Hoàn tất step-up (rate limit theo phiên)")]]))
    groups = {}
    for path, method, g, rpc in sroutes:
        groups.setdefault(path.split("/")[4], []).append((path, method, g, rpc))
    titles = {"catalog": "Catalog (sản phẩm, SKU, giá, kho, review)", "promotions": "Khuyến mãi (voucher, quà, flash sale)", "content": "Nội dung (tác giả, tag, bài viết)",
              "orders": "Đơn hàng", "cod-statements": "Đối soát COD", "shipment-events": "Vận chuyển", "staff": "Quản lý nhân viên", "passkeys": "Passkey", "sessions": "Phiên"}
    S("<h3>5.2 Các route nghiệp vụ</h3>")
    for key in sorted(groups, key=lambda k: list(titles).index(k) if k in titles else 99):
        rows = [[badge(m, m.lower()), code(p), badge("admin" if g == "require" else g, "g-" + g), e(r or "—")] for p, m, g, r in sorted(groups[key])]
        S(f"<h4>{e(titles.get(key, key))}</h4>")
        S(table(["Method", "Đường dẫn", "Mức", "RPC phía sau"], rows, "searchable"))
    S("<p class='note'>Duyệt thay đổi giá và voucher cần <b>ADMIN thứ hai</b> (gateway kiểm người yêu cầu còn là ADMIN); thay đổi nhân viên cần đăng nhập passkey trong 15 phút gần nhất; API không bỏ được ADMIN cuối.</p></section>")

    S('<section id="grpc"><h2>6. gRPC nội bộ</h2>')
    S("<p>Connect-go qua h2c trên mạng nội bộ; mỗi lời gọi mang <b>service token ký EdDSA</b> và mỗi service giữ <b>allow-list “ai được gọi RPC nào”</b>, mặc định từ chối (có test: mọi RPC phải có dòng). RPC của người dùng không nhận <code>user_id</code>: gateway chuyển <code>X-User-Token</code> và service tự verify lại.</p>")
    for sv in svcs:
        rows = [[f"<b>{e(r)}</b>", f"<small>{e(rq)} → {e(rs)}</small>", e(", ".join(allow.get((sv["name"], r), [])) or "—"), e(c[:180])] for r, rq, rs, c in sv["rpcs"]]
        S(f'<details class="svc"><summary><b>{e(sv["name"])}</b> <small>{e(sv["file"])} · {len(rows)} RPC</small></summary>{table(["RPC", "Request → Response", "Ai được gọi", "Ghi chú"], rows, "searchable")}</details>')
    S("</section>")

    S('<section id="events"><h2>7. Event bất đồng bộ</h2>')
    S("<h3>7.1 NATS JetStream (event nghiệp vụ)</h3><p>Phát bằng <b>transactional outbox</b> (ghi cùng transaction với dữ liệu; relay một leader mỗi database gửi theo thứ tự id). Consumer durable tên <code>&lt;service&gt;-&lt;mục đích&gt;</code>, at-least-once, khử trùng bằng <code>processed_events</code>, quá 10 lần → <code>failed_events</code>. Payload Protobuf, <b>chỉ id + dữ liệu tối thiểu, không dữ liệu cá nhân</b>. <span class='warn'>NATS chưa xác thực tới B9.</span></p>")
    S(table(["Stream", "Subject", "Giữ", "Dedup"], [["ORDERS", "order.>", "7 ngày", "2 phút"], ["PAYMENTS", "payment.>", "7 ngày", "2 phút"], ["USERS", "user.>, consent.>", "7 ngày", "2 phút"], ["CATALOG", "catalog.>", "7 ngày", "2 phút"], ["CONTENT", "content.>", "7 ngày", "2 phút"], ["CARTS", "cart.>", "7 ngày", "2 phút"]]))
    S("<h4>Message đã định nghĩa (<code>proto/events/*</code>)</h4>")
    S(table(["Subject", "Message", "Miền", "Field"], [[code(sub), f"<b>{e(m)}</b>", e(pk), "<small>" + e(", ".join(f"{t} {n}" for t, n in fl)) + "</small>"] for sub, m, pk, fl in evs]))
    S("<h4>Ai nghe</h4>")
    S(table(["Event", "Consumer"], [
        [code("user.deleted"), "cart (xoá giỏ/wishlist, chờ ~15 phút cho token hết hạn), order (xoá key, tách đơn), catalog, tracking — theo bảng xoá tài khoản §10"],
        [code("order.cancelled / returned / flash_sale_ended"), "catalog (trả kho, kết thúc giá flash sale), order (trả voucher/điểm)"],
        [code("payment.succeeded / failed / refunded"), "order (<code>Settle</code>: xác nhận/huỷ), notification"],
        [code("order.confirmed / cancelled"), "notification (<code>notification-order</code>) — sự kiện cũ hơn 1 giờ bị bỏ qua"],
        [code("user.role_revoked"), "catalog, order (huỷ yêu cầu chờ duyệt của tài khoản đó)"],
        [code("catalog.price_changed"), "đã phát (outbox), chưa có consumer"]]))
    S("<h3>7.2 Kafka (hành vi người dùng → bên AI)</h3><p>Chỉ <b>thu thập và ghi vào Kafka</b>; dịch vụ gợi ý của bên khác <b>tự đọc</b> (chỉ quyền READ) — hệ thống dừng ở việc ghi; event nghiệp vụ nội bộ không đi qua Kafka. Đầu vào là REST <code>sendBeacon</code> theo lô (≤ 50 event hoặc 5 giây).</p>")
    S(table(["Topic", "Khoá", "Partition", "Giữ", "Cleanup"], [[code("user-behavior.v1"), "anonymous_id", "6", "7 ngày", "delete"], [code("commerce-events.v1"), "anonymous_id", "6", "7 ngày", "delete"], [code("user-privacy.v1"), "mã ẩn danh", "3", "30 ngày", "delete"], [code("user-consent.v1"), "mã ẩn danh", "3", "vô hạn (mới nhất)", "compact"], [code("user-profile.v1"), "mã ẩn danh", "3", "vô hạn (mới nhất)", "compact"], [code("catalog-items.v1"), "product_id", "3", "vô hạn (mới nhất)", "compact"]]))
    S("<p class='note'>Trạng thái: <code>go-common/kafka</code> đã có, nhưng service <code>tracking</code> (B8.5) chưa xây.</p></section>")

    S('<section id="errors"><h2>8. Danh mục mã lỗi</h2><h3>8.1 GraphQL — <code>userErrors</code> (dữ liệu, client xử lý)</h3>')
    rows = [[f"<b>{e(n.replace('Code', ''))}</b>", code(v), e(ds)] for n in sorted(defs) if defs[n]["kind"] == "enum" and n.endswith("UserErrorCode") for v, ds in defs[n]["values"]]
    S(table(["Kiểu", "Mã", "Ý nghĩa / client làm gì"], rows, "searchable"))
    S("<h3>8.2 GraphQL — <code>errors[].extensions.code</code> (lỗi kỹ thuật)</h3>")
    gql_errors = [  # every code graph/errors.go emits must be here: checked below
        ("UNAUTHENTICATED", "Chưa đăng nhập. <code>reason: TOKEN_EXPIRED</code> = access hết hạn", "TOKEN_EXPIRED → refresh rồi hỏi lại một lần; còn lại → trang đăng nhập"),
        ("FORBIDDEN", "Thiếu/sai CSRF (<code>reason: CSRF</code>, HTTP 403)", "Refresh một lần để lấy cookie csrf mới, thử lại"),
        ("BAD_USER_INPUT", "Input sai luật ghi trong schema (độ dài, định dạng, khoảng giá trị)", "Lỗi phía client — kiểm trước khi gửi"),
        ("NOT_FOUND", "Id catalog chưa từng hợp lệ (SKU/sản phẩm lạ hoặc bị ẩn)", "Tải lại dữ liệu"),
        ("RATE_LIMITED", "Quá bucket theo field hoặc giới hạn của <code>user</code> (OTP)", "Chờ rồi thử lại"),
        ("COMPLEXITY_LIMIT_EXCEEDED", "Document vượt complexity 3000 hoặc quá nhiều mutation (gqlgen)", "Chia nhỏ query"),
        ("GRAPHQL_VALIDATION_FAILED", "Sai schema, hoặc sâu quá 10 tầng / nở quá nhiều field (gqlgen, HTTP 422)", "Lỗi triển khai hoặc query tự viết sai"),
        ("GRAPHQL_PARSE_FAILED", "Query sai cú pháp (gqlgen, HTTP 422)", "Lỗi phía client"),
        ("TRUSTED_DOCUMENT_REQUIRED", "Ngoài dev mà gửi query không kèm hash đã đăng ký", "Chỉ gửi document đã đăng ký"),
        ("PERSISTED_QUERY_NOT_FOUND", "Hash không có trong manifest của gateway đang chạy", "Thường do deploy storefront trước gateway: tải lại trang"),
        ("SERVICE_UNAVAILABLE", "Service phía sau lỗi, quá hạn hoặc breaker mở", "Thử lại có backoff"),
        ("UNAVAILABLE", "Đăng nhập tạm thời không dùng được (<code>user</code> lỗi)", "Thử lại sau"),
        ("CANCELED", "Client huỷ request giữa chừng", "Không cần xử lý"),
        ("INTERNAL", "Lỗi không dự kiến (chi tiết chỉ ở log, không lộ ra)", "Báo lỗi chung"),
        ("LIMIT_REACHED, CONSENT_REQUIRED, POLICY_OUTDATED, ROLE_HELD, INVALID_OTP, OTP_EXPIRED", "Ánh xạ dự phòng trong <code>errors.go</code>; mọi mutation hiện trả các mã này trong <code>userErrors</code> (8.1)", "Xử lý theo 8.1"),
    ]
    listed = {c for row in gql_errors for c in row[0].split(", ")}
    emitted = {a or b for a, b in re.findall(r'code(?:, msg)? = "([A-Z_]+)"|"code": "([A-Z_]+)"', (GW / "graph/errors.go").read_text())}
    if emitted - listed:
        raise SystemExit(f"graph/errors.go emits codes missing from section 8.2: {sorted(emitted - listed)}")
    S(table(["Mã", "Khi nào", "Client làm gì"], [[code(c), w, a] for c, w, a in gql_errors], "searchable"))
    S("<h3>8.3 REST — <code>error.code</code> (trích từ handler)</h3>")
    S(table(["Mã", "HTTP"], [[code(c), ", ".join(str(x) for x in sorted(v))] for c, v in sorted(ecodes.items())], "searchable"))
    S("</section>")

    S('<section id="gaps"><h2>9. Còn thiếu so với chuẩn bigtech</h2>')
    S(table(["Hạng mục", "Hiện trạng", "Việc cần làm"], [
        ["OpenAPI 3.1 cho REST admin", "Contract = proto; type TS đã sinh và kiểm lúc biên dịch, nhưng chưa có file spec", "Sinh OpenAPI từ <code>*/v1/admin.proto</code> + bảng route; render bằng Redocly"],
        ["OpenAPI cho REST công khai", "8 endpoint, chưa có spec", "Viết tay <code>openapi.yaml</code> + contract test gọi handler thật; <code>oasdiff</code> kiểm breaking"],
        ["AsyncAPI 3.0 cho NATS/Kafka", "Payload đã có ở proto; chưa có file nói subject nào, ai phát, ai nghe", "<code>asyncapi.yaml</code> tham chiếu proto; subject lấy từ <code>database-design.html</code> §8"],
        ["Error catalog tập trung", "Sinh tự động ở mục 8, nhưng nguồn còn rải rác", "Một file mã lỗi duy nhất + test mọi mã trong code đều có mặt"],
        ["Kiểm breaking trong CI", "Chạy ở pre-commit; <b>chưa có CI</b> (B9.4 hoãn)", "Chạy graphql-inspector, <code>buf breaking</code>, oasdiff trong CI"],
        ["Changelog / chính sách deprecation", "✅ <code>docs/api-changelog.html</code>; pre-commit chặn breaking GraphQL không có mục changelog", "Mở rộng cùng quy tắc cho REST và proto khi có OpenAPI/CI"],
        ["Xác thực NATS", "Container nào trong mạng cũng publish được <code>user.deleted</code>", "Xác thực + quyền theo subject ở B9"]]))
    S("</section>")

    nav = [("overview", "1. Tổng quan"), ("conventions", "2. Quy ước chung"), ("graphql", "3. GraphQL"), ("rest", "4. REST công khai"), ("staff", "5. REST quản trị"), ("grpc", "6. gRPC nội bộ"), ("events", "7. Event"), ("errors", "8. Mã lỗi"), ("gaps", "9. Còn thiếu")]
    stats = [(len(q) + len(vf), "query"), (len(mu), "mutation"), (len(sroutes) + 8, "route REST quản trị"), (sum(len(x["rpcs"]) for x in svcs), "RPC gRPC"), (len(evs), "event"), (docs_n, "trusted doc")]
    return nav, stats, "\n".join(s)


CSS = """
:root{--bg:#fbfaf8;--panel:#fff;--ink:#1f2328;--mut:#656d76;--line:#e3e0da;--acc:#c9604b;--acc2:#2f6f6d;--code:#f3f1ed;--shadow:0 1px 3px rgba(0,0,0,.06)}
@media (prefers-color-scheme:dark){:root{--bg:#16181b;--panel:#1e2125;--ink:#e6e8ea;--mut:#9aa1a9;--line:#31363c;--acc:#f0957f;--acc2:#6bb8b4;--code:#272b30;--shadow:none}}
*{box-sizing:border-box}html{scroll-behavior:smooth;scroll-padding-top:70px}
body{margin:0;background:var(--bg);color:var(--ink);font:15px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
header{position:sticky;top:0;z-index:10;background:var(--panel);border-bottom:1px solid var(--line);padding:10px 24px;display:flex;gap:16px;align-items:center;flex-wrap:wrap}
header h1{font-size:17px;margin:0;white-space:nowrap}
#q{flex:1;min-width:200px;max-width:420px;padding:8px 12px;border:1px solid var(--line);border-radius:8px;background:var(--bg);color:var(--ink);font:inherit}
.layout{display:flex;max-width:1500px;margin:0 auto}
nav{position:sticky;top:57px;align-self:flex-start;width:210px;padding:18px 12px 18px 24px;height:calc(100vh - 57px);overflow:auto;flex:none}
nav a{display:block;padding:6px 10px;border-radius:6px;color:var(--mut);text-decoration:none;font-size:14px}
nav a:hover{background:var(--code);color:var(--ink)}
main{flex:1;min-width:0;padding:8px 24px 80px}
section{margin:0 0 48px}h2{font-size:24px;margin:36px 0 12px;padding-bottom:8px;border-bottom:2px solid var(--acc)}
h3{font-size:18px;margin:28px 0 8px}h4{font-size:15px;margin:20px 0 6px;color:var(--acc2)}
p{margin:8px 0}a{color:var(--acc2)}code{background:var(--code);padding:1px 6px;border-radius:5px;font:13px ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-word}
pre{background:var(--code);padding:14px;border-radius:10px;overflow:auto;font:13px/1.5 ui-monospace,Menlo,monospace;border:1px solid var(--line)}
.stats{display:grid;grid-template-columns:repeat(auto-fit,minmax(120px,1fr));gap:10px;margin:18px 0}
.stat{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:12px 14px;box-shadow:var(--shadow)}
.stat b{display:block;font-size:26px;color:var(--acc)}.stat span{color:var(--mut);font-size:13px}
.tw{overflow-x:auto;border:1px solid var(--line);border-radius:10px;background:var(--panel);margin:10px 0;box-shadow:var(--shadow)}
table{border-collapse:collapse;width:100%;font-size:13.5px}th{background:var(--code);text-align:left;padding:8px 12px;white-space:nowrap}
td{padding:7px 12px;border-top:1px solid var(--line);vertical-align:top}tr:hover td{background:color-mix(in srgb,var(--acc) 6%,transparent)}
small{color:var(--mut)}
.b{display:inline-block;padding:1px 8px;border-radius:999px;font:700 11px ui-monospace,monospace;color:#fff;background:#6b7280;letter-spacing:.03em}
.b.get{background:#2f7d4f}.b.post{background:#b3541e}.b.patch{background:#7c4dbd}.b.delete{background:#b3261e}
.b.gql{background:#c2185b}.b.rest{background:#1b6ec2}.b.grpc{background:#00796b}.b.evt{background:#8a6d00}
.b.g-read{background:#2f7d4f}.b.g-write{background:#c27b00}.b.g-step{background:#b3261e}.b.g-require{background:#7c4dbd}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(300px,1fr));gap:12px;margin:12px 0}
.card{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:12px 16px;box-shadow:var(--shadow)}.card h4{margin:0 0 4px}.card p{margin:0;font-size:14px}
.two{display:grid;grid-template-columns:repeat(auto-fit,minmax(340px,1fr));gap:14px}
.note{background:color-mix(in srgb,var(--acc) 10%,var(--panel));border-left:4px solid var(--acc);padding:10px 14px;border-radius:6px;font-size:14px}
.warn{color:#b3261e;font-weight:600}
.flow{display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin:12px 0;padding:14px;background:var(--panel);border:1px solid var(--line);border-radius:10px}
.node{padding:8px 12px;border-radius:8px;border:1px solid var(--line);text-align:center;font-size:13px;background:var(--code)}
.node.gw{background:var(--acc);color:#fff;border-color:var(--acc)}.node.gw small{color:#fff}.node.edge{border-color:var(--acc2)}.node.svc{border-color:#8a6d00}.arr{color:var(--mut);font-size:13px}
details{background:var(--panel);border:1px solid var(--line);border-radius:10px;margin:6px 0;padding:0 14px}
details>summary{cursor:pointer;padding:10px 0;list-style:none}details>summary::before{content:"▸ ";color:var(--acc)}details[open]>summary::before{content:"▾ "}
details[open]{padding-bottom:10px}.vals{margin:4px 0;padding-left:20px}.vals li{margin:2px 0}
.hide{display:none!important}
@media(max-width:860px){nav{display:none}main{padding:8px 14px 60px}header{padding:10px 14px}}
@media print{header,nav{display:none}}
"""

JS = """
const q=document.getElementById('q');
q.addEventListener('input',()=>{const v=q.value.trim().toLowerCase();
 document.querySelectorAll('table.searchable tbody tr').forEach(r=>r.classList.toggle('hide',v&&!r.textContent.toLowerCase().includes(v)));
 document.querySelectorAll('details.ty,details.svc').forEach(d=>{const hit=v&&d.textContent.toLowerCase().includes(v);d.classList.toggle('hide',v&&!hit);if(v&&hit)d.open=true;});});
function openHash(){const t=document.getElementById(location.hash.slice(1));if(t&&t.tagName==='DETAILS')t.open=true;}
addEventListener('hashchange',openHash);openHash();
"""


def main():
    nav, stats, body = build()
    n = "".join(f'<a href="#{i}">{e(t)}</a>' for i, t in nav)
    st = "".join(f'<div class="stat"><b>{v}</b><span>{e(k)}</span></div>' for v, k in stats)
    doc = f"""<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Nhà Bé — API Design</title><style>{CSS}</style></head><body>
<header><h1>Nhà Bé · API Design</h1><small>sinh tự động {date.today().isoformat()} bởi docs/tools/gen_api_doc.py — đừng sửa tay</small><input id="q" type="search" placeholder="Tìm field, route, RPC, mã lỗi…" aria-label="Tìm"></header>
<div class="layout"><nav>{n}</nav><main><div class="stats">{st}</div>{body}</main></div><script>{JS}</script></body></html>"""
    out = ROOT / "docs/api-design.html"
    out.write_text(doc, encoding="utf-8")
    print(f"wrote {out} ({len(doc) // 1024} KiB)")


if __name__ == "__main__":
    main()
