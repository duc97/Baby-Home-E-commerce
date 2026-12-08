"""A stand-in for the gateway for edge-test.sh: :8080 answers every request with the headers Envoy forwarded and logs one line
per request; :9090 /readyz is 503 while /tmp/unready exists. STAFF_PORT adds a second listener that answers as the staff-api
(`who: staff`); WHO names the main one in the answer. Test only."""
import json, os, socket, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Api(BaseHTTPRequestHandler):
    who = os.environ.get("WHO", "")

    def do_GET(self):
        if self.path.startswith("/api/slow"):
            time.sleep(22)  # a createOrder: longer than Envoy's default route timeout (15 s), shorter than ours (30 s)
        body = json.dumps({"host": socket.gethostname(), "who": self.who, "path": self.path, "headers": dict(self.headers)}).encode()
        print("REQ", self.path, flush=True)
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    do_POST = do_GET

    def log_message(self, *_):
        pass


class Ops(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(503 if os.path.exists("/tmp/unready") else 200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *_):
        pass


class Staff(Api):
    who = "staff"


ThreadingHTTPServer.request_queue_size = 256  # the default backlog of 5 refuses a burst of parallel connections
threading.Thread(target=ThreadingHTTPServer(("", 9090), Ops).serve_forever, daemon=True).start()
if os.environ.get("STAFF_PORT"):
    threading.Thread(target=ThreadingHTTPServer(("", int(os.environ["STAFF_PORT"])), Staff).serve_forever, daemon=True).start()
ThreadingHTTPServer(("", int(os.environ.get("API_PORT", "8080"))), Api).serve_forever()  # 3000 as the storefront
