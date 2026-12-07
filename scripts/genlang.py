#!/usr/bin/env python3
"""Generate internal/wt/hudlang_gen.go from War Thunder's own lang files.

The HUD kill feed that the game serves on localhost:8111 (/hudmsg) is built from
localized phrases. This script reads them from the game's lang tables and writes a
small Go table, so the parser understands every game language.

Input, one of:
  --game DIR      the War Thunder install folder: reads DIR/lang/*.csv if the game
                  dumped them, else unpacks DIR/lang.vromfs.bin (needs the `zstd` tool)
  --vromfs FILE   a lang.vromfs.bin file (needs the `zstd` tool)
  --lang-dir DIR  a folder that holds ui.csv and unlocks_streaks.csv
                  (for example an unpacked lang.vromfs.bin_u/lang)

Only the short phrases below are written out; the game files are not copied.

Usage:
  python3 scripts/genlang.py --game "/path/to/War Thunder"
"""

import argparse
import csv
import io
import os
import re
import struct
import subprocess
import sys
import unicodedata

OUT = os.path.join(os.path.dirname(__file__), "..", "internal", "wt", "hudlang_gen.go")

# lang key -> (Go verb, kind). The battle log joins "<who> <verb> <whom>" for the
# two-party keys and "<whom> <verb>" for the one-party keys (crash, exit, air defense).
KEYS = [
    ("NET_UNIT_KILLED_FM", "VerbShotDown", "pair"),
    ("NET_UNIT_KILLED_GM", "VerbDestroyed", "pair"),
    ("NET_UNIT_CRITICAL_HIT", "VerbCritical", "pair"),
    ("NET_UNIT_CRITICAL_HIT_BURN", "VerbSetAfire", "pair"),
    ("NET_UNIT_SEVERE_DAMAGE", "VerbSevere", "pair"),
    ("NET_PLAYER_HAS_CRASHED", "VerbCrashed", "solo"),
    ("NET_PLAYER_GM_HAS_DESTROYED", "VerbWrecked", "solo"),
    ("NET_PLAYER_EXITED", "VerbLeft", "solo"),
    ("NET_PLAYER_SHOT_BY_AIR_DEFENCE", "VerbAirDefense", "solo"),
]
# "<who> <text>" for another player's streak or award; default/other holds "%s".
STREAK_DEFAULT = "streaks/default/other"
STREAK_OTHER = re.compile(r"^streaks/.+/other$")


def deobfuscate(body):
    """Undo the XOR on the head and tail of a zstd VROMFS body."""
    head = struct.pack("<4I", 0xAA55AA55, 0xF00FF00F, 0xAA55AA55, 0x12481248)
    tail = struct.pack("<4I", 0x12481248, 0xAA55AA55, 0xF00FF00F, 0xAA55AA55)
    b = bytearray(body)
    if len(b) >= 16:
        for i in range(16):
            b[i] ^= head[i]
    if len(b) >= 32:
        t = (len(b) & 0x03FFFFFC) - 16
        for i in range(16):
            b[t + i] ^= tail[i]
    return bytes(b)


def read_vromfs(path, wanted):
    """Return {name: bytes} for the wanted file names in a VROMFS file."""
    data = open(path, "rb").read()
    magic = data[:4]
    if magic not in (b"VRFs", b"VRFx"):
        sys.exit(f"{path}: not a VROMFS file")
    word = struct.unpack("<I", data[12:16])[0]
    size, typ = word & 0x03FFFFFF, word >> 24
    off = 16
    if magic == b"VRFx":
        off += struct.unpack("<H", data[16:18])[0]
    if typ == 0xC0:
        body = deobfuscate(data[off:off + size])
        try:
            r = subprocess.run(["zstd", "-d", "-c", "-q"], input=body, capture_output=True, check=True)
        except FileNotFoundError:
            sys.exit("the zstd tool is needed to unpack lang.vromfs.bin (install zstd)")
        body = r.stdout
    elif typ == 0x80 and size == 0:
        body = data[off:]
    else:
        sys.exit(f"{path}: unsupported VROMFS packing 0x{typ:02x}")
    names_off, count = struct.unpack("<II", body[:8])
    data_off = struct.unpack("<I", body[16:20])[0]
    q = struct.unpack("<I", body[names_off:names_off + 4])[0]
    out = {}
    for i in range(count):
        e = body.index(b"\0", q)
        name = body[q:e].decode("utf-8", "replace")
        q = e + 1
        base = name.rsplit("/", 1)[-1]
        if base in wanted:
            o, n = struct.unpack("<II", body[data_off + 16 * i:data_off + 16 * i + 8])
            out[base] = body[o:o + n]
    return out


def unescape(s):
    """The game's loader turns \\t, \\n and \\r into the real characters."""
    return re.sub(r"\\([tnr])", lambda m: {"t": "\t", "n": "\n", "r": "\r"}[m.group(1)], s)


def read_table(raw):
    rows = list(csv.reader(io.StringIO(raw.decode("utf-8-sig")), delimiter=";"))
    header = [h.strip("<>") for h in rows[0]]
    langs = []
    for i, h in enumerate(header[1:], 1):
        if h in ("Comments", "max_chars") or not h:
            break
        langs.append((i, h))
    table = {}
    for r in rows[1:]:
        if r:
            table[r[0]] = r
    return langs, table


def load(args):
    wanted = {"ui.csv", "unlocks_streaks.csv"}
    files = {}
    if args.lang_dir or args.game:
        d = args.lang_dir or os.path.join(args.game, "lang")
        if os.path.isdir(d):
            for w in wanted:
                p = os.path.join(d, w)
                if os.path.exists(p):
                    files[w] = open(p, "rb").read()
    if len(files) < len(wanted):
        v = args.vromfs or (args.game and os.path.join(args.game, "lang.vromfs.bin"))
        if not v or not os.path.exists(v):
            sys.exit("no lang files found: pass --game, --vromfs or --lang-dir")
        files = read_vromfs(v, wanted)
    missing = wanted - files.keys()
    if missing:
        sys.exit(f"missing lang files: {sorted(missing)}")
    return files


def game_version(game):
    if not game:
        return ""
    p = os.path.join(game, "warthunder.yup")
    if not os.path.exists(p):
        return ""
    m = re.search(rb"7:version(\d+):", open(p, "rb").read())
    if not m:
        return ""
    start = m.end()
    return open(p, "rb").read()[start:start + int(m.group(1))].decode()


def norm(s):
    return re.sub(r"[\s​]+", "", s).lower()


# Languages written without spaces between words.
CJK = {"Chinese", "Japanese", "Korean", "TChinese", "HChinese"}


def flags(text, langs):
    """Go phrase flags. flagGlued: the phrase starts with punctuation, so the space
    between the name and the phrase may be missing (Turkish ', "%s" ...'). flagCJK:
    only CJK languages use the phrase, so every space in and around it may be missing."""
    f = []
    if not text.startswith("%s") and unicodedata.category(text[0]).startswith("P"):
        f.append("flagGlued")
    if langs and all(l in CJK for l in langs):
        f.append("flagCJK")
    return " | ".join(f) or "0"


def go_str(s):
    out = '"'
    for ch in s:
        if ch == '"':
            out += '\\"'
        elif ch == "\\":
            out += "\\\\"
        elif ch == "\t":
            out += "\\t"
        elif ch == "\n":
            out += "\\n"
        elif ch == "\r":
            out += "\\r"
        elif ch == "​":
            out += "\\u200b"
        else:
            out += ch
    return out + '"'


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--game")
    ap.add_argument("--vromfs")
    ap.add_argument("--lang-dir")
    ap.add_argument("--version", help="game version for the header (read from warthunder.yup with --game)")
    ap.add_argument("-o", "--out", default=OUT)
    args = ap.parse_args()

    files = load(args)
    langs, ui = read_table(files["ui.csv"])
    slangs, streaks = read_table(files["unlocks_streaks.csv"])
    if [h for _, h in langs] != [h for _, h in slangs]:
        sys.exit("ui.csv and unlocks_streaks.csv list different languages")
    names = [h for _, h in langs]
    if len(names) > 32:
        sys.exit("more than 32 languages: widen the bit mask")

    # (verb, kind, text) -> language bit mask
    phrases = {}

    def add(verb, kind, text, li):
        text = unescape(text).strip(" ")
        if not text.strip():
            return
        k = (verb, kind, text)
        phrases[k] = phrases.get(k, 0) | (1 << li)

    for key, verb, kind in KEYS:
        row = ui.get(key)
        if row is None:
            sys.exit(f"ui.csv has no {key}")
        for li, (col, _) in enumerate(langs):
            add(verb, kind, row[col] if col < len(row) else "", li)

    for key in sorted(streaks):
        if key == STREAK_DEFAULT or STREAK_OTHER.match(key):
            row = streaks[key]
            for li, (col, _) in enumerate(langs):
                add("VerbAchieved", "achieve", row[col] if col < len(row) else "", li)

    # one text must not mean two things
    seen = {}
    for (verb, kind, text) in phrases:
        k = (kind == "pair", norm(text))
        if k in seen and seen[k] != verb:
            sys.exit(f"phrase {text!r} means both {seen[k]} and {verb}")
        seen[k] = verb

    order = {v: i for i, (_, v, _) in enumerate(KEYS)}
    order["VerbAchieved"] = len(order)
    items = sorted(phrases.items(), key=lambda kv: (order[kv[0][0]], kv[0][2]))

    version = args.version or game_version(args.game)
    w = []
    w.append("// Code generated by scripts/genlang.py from the War Thunder lang files; DO NOT EDIT.")
    if version:
        w.append(f"// Game version {version}.")
    w.append("")
    w.append("package wt")
    w.append("")
    w.append("// HudLanguages are the game's languages, in the order of the lang tables.")
    w.append("var HudLanguages = []string{")
    for n in names:
        w.append(f"\t{go_str(n)},")
    w.append("}")
    w.append("")
    w.append("// hudPhrases are the kill feed phrases per game language (bit i = HudLanguages[i]).")
    w.append("var hudPhrases = []hudPhrase{")
    for (verb, kind, text), mask in items:
        w.append(f"\t{{{verb}, phrase{kind.capitalize()}, 0x{mask:06x}, {flags(text, [n for i, n in enumerate(names) if mask >> i & 1])}, {go_str(text)}}},")
    w.append("}")
    w.append("")
    with open(args.out, "w", encoding="utf-8") as f:
        f.write("\n".join(w))
    print(f"wrote {len(items)} phrases in {len(names)} languages to {os.path.relpath(args.out)}")


if __name__ == "__main__":
    main()
