#!/usr/bin/env python3
"""Sinh docs/database-diagram.html từ các khối CREATE TABLE trong docs/database-design.html.

Chạy từ gốc repo:   python3 docs/tools/gen_db_diagram.py
Chỉ dùng thư viện chuẩn của Python. Sửa schema trong database-design.html → chạy lại lệnh này.

Tham chiếu mềm giữa các database (cột uuid, không phải khoá ngoại — database-design.html §1)
được khai báo tay ở SOFT bên dưới; script dừng với lỗi nếu một tham chiếu trỏ tới bảng/cột
không còn tồn tại, để sơ đồ không lặng lẽ lệch khỏi schema.
"""
import json
import html
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs" / "database-design.html"
TEMPLATE = Path(__file__).with_name("db_diagram_template.html")
OUT = ROOT / "docs" / "database-diagram.html"

# Heading nào mở ra database nào (và nhãn nhóm hiển thị trên thẻ bảng). None = bỏ qua SQL bên dưới.
SECTIONS = [
    (r"^### 1\.1\.", "shared", None),
    (r"^## 2\. ", "catalog", None),
    (r"^## 3\. ", "user", None),
    (r"^## 4\. ", "cart", None),
    (r"^### 5\.1\.", "order", "Đơn hàng"),
    (r"^### 5\.2\.", "order", "Vận chuyển"),
    (r"^### 5\.3\.", "order", "Khuyến mãi"),
    (r"^### 5\.4\.", "order", "Điểm thưởng"),
    (r"^### 6\.1\.", "payment", None),
    (r"^### 6\.2\.", "content", None),
    (r"^### 6\.3\.", "notification", None),
    (r"^### 6\.4\.", None, None),
    (r"^### 6\.5\.", "config", None),
    (r"^## 7\. ", None, None),
]

# Tham chiếu mềm: (database.bảng, cột, database.bảng được trỏ tới)
SOFT = [
    ("catalog.stock_reservations", "order_id", "order.orders"),
    ("catalog.lot_allocations", "order_id", "order.orders"),
    ("catalog.sku_price_schedules", "source_ref", "order.flash_sales"),
    ("catalog.sku_price_history", "changed_by", "user.users"),
    ("catalog.inventory_movements", "created_by", "user.users"),
    ("catalog.warehouses", "province_code", "user.admin_divisions"),
    ("catalog.reviews", "user_id", "user.users"),
    ("catalog.reviews", "order_id", "order.orders"),
    ("cart.carts", "user_id", "user.users"),
    ("cart.cart_items", "sku_id", "catalog.skus"),
    ("cart.merged_guest_carts", "user_id", "user.users"),
    ("cart.wishlist_items", "user_id", "user.users"),
    ("cart.wishlist_items", "product_id", "catalog.products"),
    ("order.orders", "user_id", "user.users"),
    ("order.orders", "ship_province_code", "user.admin_divisions"),
    ("order.orders", "ship_ward_code", "user.admin_divisions"),
    ("order.order_items", "sku_id", "catalog.skus"),
    ("order.order_items", "product_id", "catalog.products"),
    ("order.idempotency_keys", "user_id", "user.users"),
    ("order.carrier_division_map", "division_code", "user.admin_divisions"),
    ("order.voucher_assignments", "user_id", "user.users"),
    ("order.voucher_user_usage", "user_id", "user.users"),
    ("order.voucher_redemptions", "user_id", "user.users"),
    ("order.gift_rules", "trigger_sku_id", "catalog.skus"),
    ("order.gift_rules", "gift_sku_id", "catalog.skus"),
    ("order.flash_sale_items", "sku_id", "catalog.skus"),
    ("order.flash_sale_purchases", "user_id", "user.users"),
    ("order.loyalty_accounts", "user_id", "user.users"),
    ("payment.payments", "order_id", "order.orders"),
    ("payment.cod_settlement_lines", "order_id", "order.orders"),
    ("notification.notifications", "order_id", "order.orders"),
]

CONSTRAINT_PREFIXES = ("CONSTRAINT", "PRIMARY", "UNIQUE", "FOREIGN", "EXCLUDE", "CHECK")


def page_lines(page):
    """Dựng lại dạng dòng "## tiêu đề" và khối ```sql từ trang HTML, đủ cho sql_chunks()."""
    lines = []
    for m in re.finditer(r'<h([1-6])[^>]*>(.*?)</h\1>|<pre><code class="language-sql">(.*?)</code></pre>', page, re.S):
        if m.group(3) is not None:
            lines += ["```sql", *html.unescape(m.group(3)).rstrip("\n").split("\n"), "```"]
        else:
            text = re.sub(r'<a class="anchor".*?</a>', "", m.group(2), flags=re.S)
            text = re.sub(r"</?code>", "`", text)
            lines.append("#" * int(m.group(1)) + " " + html.unescape(re.sub(r"<[^>]+>", "", text)))
    return "\n".join(lines)


def sql_chunks(text):
    """Trả về danh sách (database, nhóm, sql) cho mọi khối ```sql nằm dưới một heading có database."""
    current, chunks, buf, in_sql = (None, None), [], [], False
    for line in text.split("\n"):
        for rx, db, grp in SECTIONS:
            if re.match(rx, line):
                current = (db, grp)
        if line.startswith("```sql"):
            in_sql, buf = True, []
        elif in_sql and line.startswith("```"):
            in_sql = False
            if current[0]:
                chunks.append((current[0], current[1], "\n".join(buf)))
        elif in_sql:
            buf.append(line)
    return chunks


def strip_comments(sql):
    return "\n".join(l.split("--")[0] for l in sql.split("\n"))


def split_top_level(body):
    """Tách phần thân CREATE TABLE theo dấu phẩy ở mức ngoài cùng (bỏ qua phẩy trong ngoặc)."""
    parts, depth, cur = [], 0, ""
    for ch in body:
        depth += (ch == "(") - (ch == ")")
        if ch == "," and depth == 0:
            parts.append(cur)
            cur = ""
        else:
            cur += ch
    parts.append(cur)
    return [p.strip() for p in parts if p.strip()]


def column_comments(raw_body):
    """Ghi chú '-- ...' ở cuối dòng định nghĩa cột → hiện trong bảng chi tiết của sơ đồ."""
    out = {}
    for line in raw_body.split("\n"):
        m = re.match(r"\s*([a-z_][a-z0-9_]*)\s+[a-z].*?--\s*(.+)$", line)
        if m and m.group(1).upper() not in CONSTRAINT_PREFIXES:
            out[m.group(1)] = m.group(2).strip()
    return out


def parse_table(db, grp, name, body, raw_body):
    comments = column_comments(raw_body) if raw_body else {}
    cols, pk, fks, uniques = [], set(), [], set()
    for part in split_top_level(body):
        up = part.upper()
        if up.startswith("PRIMARY KEY"):
            pk |= {c.strip() for c in re.search(r"\((.*?)\)", part).group(1).split(",")}
            continue
        if up.startswith("UNIQUE"):
            cs = [c.strip() for c in re.search(r"\((.*?)\)", part).group(1).split(",")]
            if len(cs) == 1:
                uniques.add(cs[0])
            continue
        if up.startswith("FOREIGN KEY"):
            fm = re.search(r"FOREIGN KEY\s*\((.*?)\)\s+REFERENCES\s+(\w+)", part)
            fks += [{"col": c.strip(), "table": fm.group(2)} for c in fm.group(1).split(",")]
            continue
        if up.startswith(CONSTRAINT_PREFIXES):
            continue
        m = re.match(r"(\w+)\s+(.+)", part, re.S)
        if not m:
            continue
        col, rest = m.group(1), " ".join(m.group(2).split())
        if "PRIMARY KEY" in rest.upper():
            pk.add(col)
        if re.search(r"\bUNIQUE\b", rest, re.I):
            uniques.add(col)
        ref = re.search(r"REFERENCES (\w+)\(", rest)
        if ref:
            fks.append({"col": col, "table": ref.group(1)})
        cols.append({
            "name": col,
            "type": re.match(r"([a-z]+(?:\(\d+(?:,\d+)?\))?(?:\[\])?)", rest).group(1),
            "nullable": "NOT NULL" not in rest.upper() and "PRIMARY KEY" not in rest.upper(),
            "generated": "GENERATED" in rest.upper(),
            "note": comments.get(col, ""),
        })
    for c in cols:
        c["pk"] = c["name"] in pk
        c["unique"] = c["name"] in uniques
        c["fk"] = next((f["table"] for f in fks if f["col"] == c["name"]), None)
    return {"db": db, "name": name, "group": grp, "columns": cols, "fks": fks}


def parse(text):
    tables, order = {}, []
    for db, grp, raw in sql_chunks(text):
        sql = strip_comments(raw)
        for m in re.finditer(r"CREATE TABLE (\w+) \((.*?)\)\s*(WITH \([^)]*\))?\s*;", sql, re.S):
            name = m.group(1)
            raw_m = re.search(r"CREATE TABLE " + name + r" \((.*?)\n\)", raw, re.S)
            tables[f"{db}.{name}"] = parse_table(db, grp, name, m.group(2), raw_m.group(1) if raw_m else "")
            order.append(f"{db}.{name}")
        # ALTER TABLE ... ADD CONSTRAINT ... FOREIGN KEY (a, b) REFERENCES t (...)
        for am in re.finditer(r"ALTER TABLE (\w+)(.*?);", sql, re.S):
            t = tables[f"{db}.{am.group(1)}"]
            for fm in re.finditer(r"FOREIGN KEY\s*\((.*?)\)\s+REFERENCES\s+(\w+)", am.group(2)):
                col = fm.group(1).split(",")[0].strip()   # cột đầu của FK ghép là cột "trỏ đi"
                t["fks"].append({"col": col, "table": fm.group(2)})
                for c in t["columns"]:
                    if c["name"] == col:
                        c["fk"] = fm.group(2)
    return {"tables": [tables[k] for k in order]}


def main():
    model = parse(page_lines(DOC.read_text(encoding="utf-8")))
    names = {f"{t['db']}.{t['name']}": t for t in model["tables"]}
    soft = []
    for frm, col, to in SOFT:
        if frm not in names or to not in names or not any(c["name"] == col for c in names[frm]["columns"]):
            raise SystemExit(f"Tham chiếu mềm không còn khớp schema: {frm}.{col} -> {to}")
        soft.append({"from": frm, "col": col, "to": to})
    html = TEMPLATE.read_text(encoding="utf-8")
    # Chỗ đánh dấu có thể bị formatter chèn khoảng trắng ("/*__MODEL__*/ null") — chấp nhận cả hai,
    # và dừng hẳn nếu không tìm thấy: thiếu dữ liệu thì trang sơ đồ trống mà không báo lỗi gì.
    for marker, value in (("MODEL", model), ("SOFT", soft)):
        html, n = re.subn(r"/\*__" + marker + r"__\*/\s*null", lambda _: json.dumps(value, ensure_ascii=False), html)
        if n != 1:
            raise SystemExit(f"Không tìm thấy chỗ đánh dấu /*__{marker}__*/null trong {TEMPLATE.name}")
    OUT.write_text(html, encoding="utf-8")
    by_db = {}
    for t in model["tables"]:
        by_db[t["db"]] = by_db.get(t["db"], 0) + 1
    fks = sum(len(t["fks"]) for t in model["tables"])
    print(f"{OUT.relative_to(ROOT)}: {len(model['tables'])} bảng, {fks} khoá ngoại, {len(soft)} tham chiếu mềm — {by_db}")


if __name__ == "__main__":
    main()
