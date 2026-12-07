#!/usr/bin/env python3
"""Fake War Thunder 8111 server for testing Love Thunder without the game.

Run: python3 scripts/fake8111.py [port] [de]   then point Love Thunder at 127.0.0.1:<port>.
"de" plays the battle with German kill feed lines.
It plays a short tank battle as nickname "PlayerOne": kills, fire, crew loss, death, win.
"""
import json, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

START = time.time()
SCRIPT = [  # (seconds after start, hud line)
    (4, "=TAG= PlayerOne (Tiger H1) destroyed Enemy_1 (T-34 (1942))"),
    (8, "=TAG= PlayerOne (Tiger H1) set afire Enemy_2 (KV-1)"),
    (11, "=TAG= PlayerOne (Tiger H1) destroyed Enemy_2 (KV-1)"),
    (14, "=TAG= PlayerOne (Tiger H1) shot down Enemy_3 (IL-2)"),
    (18, "Enemy_4 (SU-152) critically damaged =TAG= PlayerOne (Tiger H1)"),
    (19, "Enemy_4 (SU-152) set afire =TAG= PlayerOne (Tiger H1)"),
    (26, "Enemy_4 (SU-152) destroyed =TAG= PlayerOne (Tiger H1)"),
]
# the same battle with a German client: the game builds the lines from its lang files
SCRIPT_DE = [
    (4, "=TAG= PlayerOne (Tiger H1) zerstört Enemy_1 (T-34 (1942))"),
    (8, "=TAG= PlayerOne (Tiger H1) in Brand gesetzt Enemy_2 (KV-1)"),
    (11, "=TAG= PlayerOne (Tiger H1) zerstört Enemy_2 (KV-1)"),
    (14, "=TAG= PlayerOne (Tiger H1) abgeschossen Enemy_3 (IL-2)"),
    (18, "Enemy_4 (SU-152) kritisch beschädigt =TAG= PlayerOne (Tiger H1)"),
    (19, "Enemy_4 (SU-152) in Brand gesetzt =TAG= PlayerOne (Tiger H1)"),
    (26, "Enemy_4 (SU-152) zerstört =TAG= PlayerOne (Tiger H1)"),
]
if len(sys.argv) > 2 and sys.argv[2].lower() in ("de", "german"):
    SCRIPT = SCRIPT_DE
END_AT = 34

def t(): return time.time() - START

def lines(after):
    out = []
    for i, (at, msg) in enumerate(SCRIPT, start=1):
        if at <= t() and i > after:
            out.append({"id": i, "msg": msg, "sender": "", "enemy": False, "mode": "", "time": int(at)})
    return out

class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send(self, obj):
        b = json.dumps(obj).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_GET(self):
        u = urlparse(self.path); q = parse_qs(u.query)
        alive = t() < 26
        if u.path == "/map_info.json":
            self.send({"valid": t() > 1, "map_generation": 1, "hud_type": 1})
        elif u.path == "/hudmsg":
            self.send({"events": [], "damage": lines(int(q.get("lastDmg", ["0"])[0]))})
        elif u.path == "/indicators":
            if not alive:
                self.send({"valid": False}); return
            crew = 5 if t() < 21 else 3
            self.send({"valid": True, "army": "tank", "type": "tankModels/germ_pzkpfw_vi_ausf_h1_tiger",
                       "speed": 25.0, "crew_total": 5.0, "crew_current": float(crew)})
        elif u.path == "/state":
            self.send({"valid": False})
        elif u.path == "/mission.json":
            self.send({"objectives": None, "status": "running" if t() < END_AT else "success"})
        else:
            self.send_error(404)

port = int(sys.argv[1]) if len(sys.argv) > 1 else 18111
print(f"fake 8111 on 127.0.0.1:{port}")
ThreadingHTTPServer(("127.0.0.1", port), H).serve_forever()
