#!/usr/bin/env python3
"""Regenerate plugins/cmd/flight/icons_gen.go from the SVGs in
plugins/cmd/flight/icons/ (ADS-B Radar free aircraft icons).

The icons are flattened into polygon contours in thousandths of half the
largest dimension. Each pair is (forward, right): positive forward points to
the nose, positive right points to the right wing. The plugin rotates the
contours along the track with an even-odd fill.

Run from the repository root:

    python3 scripts/flighticons/main.py
"""
import math
import os
import re
import sys
import xml.etree.ElementTree as ET

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
ICON_DIR = os.path.join(ROOT, "plugins", "cmd", "flight", "icons")
OUT = os.path.join(ROOT, "plugins", "cmd", "flight", "icons_gen.go")

IDENTITY = (1.0, 0.0, 0.0, 1.0, 0.0, 0.0)


def mul(p, q):
    pa, pb, pc, pd, pe, pf = p
    qa, qb, qc, qd, qe, qf = q
    return (
        pa * qa + pc * qb,
        pb * qa + pd * qb,
        pa * qc + pc * qd,
        pb * qc + pd * qd,
        pa * qe + pc * qf + pe,
        pb * qe + pd * qf + pf,
    )


def apply(m, x, y):
    a, b, c, d, e, f = m
    return a * x + c * y + e, b * x + d * y + f


TOKEN_RE = re.compile(r"\s*([a-zA-Z]+)\(([^)]*)\)")
NUMBER_RE = re.compile(r"[-+]?(?:\d*\.\d+|\d+\.?)(?:[eE][-+]?\d+)?")


def parse_transform(value):
    m = IDENTITY
    if not value:
        return m
    pos = 0
    for tok in TOKEN_RE.finditer(value):
        if value[pos:tok.start()].strip(" ,\t\r\n"):
            raise ValueError("bad transform %r" % value)
        pos = tok.end()
        name = tok.group(1)
        nums = [float(x) for x in re.split(r"[\s,]+", tok.group(2).strip()) if x]
        if name == "matrix" and len(nums) == 6:
            t = tuple(nums)
        elif name == "translate" and len(nums) in (1, 2):
            t = (1.0, 0.0, 0.0, 1.0, nums[0], nums[1] if len(nums) > 1 else 0.0)
        elif name == "scale" and len(nums) in (1, 2):
            sx = nums[0]
            sy = nums[1] if len(nums) > 1 else sx
            t = (sx, 0.0, 0.0, sy, 0.0, 0.0)
        else:
            raise ValueError("unsupported transform %r" % tok.group(0))
        m = mul(m, t)
    if value[pos:].strip(" ,\t\r\n"):
        raise ValueError("bad transform %r" % value)
    return m


class Path:
    def __init__(self, s):
        self.s = s
        self.i = 0
        self.n = len(s)
        self.cx = self.cy = 0.0
        self.sx = self.sy = 0.0
        self.prev = None
        self.cubic_x = self.cubic_y = 0.0
        self.quad_x = self.quad_y = 0.0
        self.contours = []
        self.cur = []

    def skip(self):
        while self.i < self.n and self.s[self.i] in " \t\r\n,":
            self.i += 1

    def num(self):
        self.skip()
        m = NUMBER_RE.match(self.s, self.i)
        if not m:
            raise ValueError("missing number in %r at %d" % (self.s, self.i))
        self.i = m.end()
        return float(m.group(0))

    def flag(self):
        self.skip()
        if self.i >= self.n or self.s[self.i] not in "01":
            raise ValueError("missing arc flag in %r at %d" % (self.s, self.i))
        v = self.s[self.i] == "1"
        self.i += 1
        return v

    def done(self):
        self.finish()

    def finish(self):
        if len(self.cur) >= 3:
            self.contours.append(self.cur)
        self.cur = []

    def add(self, x, y):
        if self.cur:
            px, py = self.cur[-1]
            if abs(px - x) < 1e-9 and abs(py - y) < 1e-9:
                return
        self.cur.append((x, y))

    def run(self):
        last = None
        while True:
            self.skip()
            if self.i >= self.n:
                break
            ch = self.s[self.i]
            if ch.isalpha():
                self.i += 1
                c = ch
            else:
                if last is None:
                    raise ValueError("path starts with a number")
                c = last
                if c == "M":
                    c = "L"
                elif c == "m":
                    c = "l"
            self.command(c)
            if c == "M":
                last = "L"
            elif c == "m":
                last = "l"
            elif c in "Zz":
                last = None
            else:
                last = c
        self.finish()
        return self.contours

    def command(self, c):
        if c in "Mm":
            x, y = self.num(), self.num()
            if c == "m":
                x, y = x + self.cx, y + self.cy
            self.finish()
            self.cx = self.sx = x
            self.cy = self.sy = y
            self.add(x, y)
            self.prev = None
        elif c in "Ll":
            x, y = self.num(), self.num()
            if c == "l":
                x, y = x + self.cx, y + self.cy
            self.add(x, y)
            self.cx, self.cy, self.prev = x, y, "L"
        elif c in "Hh":
            x = self.num()
            if c == "h":
                x += self.cx
            self.add(x, self.cy)
            self.cx, self.prev = x, "L"
        elif c in "Vv":
            y = self.num()
            if c == "v":
                y += self.cy
            self.add(self.cx, y)
            self.cy, self.prev = y, "L"
        elif c in "Cc":
            x1, y1, x2, y2, x, y = (self.num() for _ in range(6))
            if c == "c":
                x1 += self.cx
                y1 += self.cy
                x2 += self.cx
                y2 += self.cy
                x += self.cx
                y += self.cy
            self.cubic(x1, y1, x2, y2, x, y)
            self.cubic_x, self.cubic_y = x2, y2
            self.prev = "C"
        elif c in "Ss":
            x2, y2, x, y = self.num(), self.num(), self.num(), self.num()
            if c == "s":
                x2 += self.cx
                y2 += self.cy
                x += self.cx
                y += self.cy
            if self.prev in ("C", "S"):
                x1, y1 = 2 * self.cx - self.cubic_x, 2 * self.cy - self.cubic_y
            else:
                x1, y1 = self.cx, self.cy
            self.cubic(x1, y1, x2, y2, x, y)
            self.cubic_x, self.cubic_y = x2, y2
            self.prev = "S"
        elif c in "Qq":
            x1, y1, x, y = self.num(), self.num(), self.num(), self.num()
            if c == "q":
                x1 += self.cx
                y1 += self.cy
                x += self.cx
                y += self.cy
            self.quad(x1, y1, x, y)
            self.quad_x, self.quad_y = x1, y1
            self.prev = "Q"
        elif c in "Tt":
            x, y = self.num(), self.num()
            if c == "t":
                x += self.cx
                y += self.cy
            if self.prev in ("Q", "T"):
                x1, y1 = 2 * self.cx - self.quad_x, 2 * self.cy - self.quad_y
            else:
                x1, y1 = self.cx, self.cy
            self.quad(x1, y1, x, y)
            self.quad_x, self.quad_y = x1, y1
            self.prev = "T"
        elif c in "Aa":
            rx, ry, rot = self.num(), self.num(), self.num()
            large, sweep = self.flag(), self.flag()
            x, y = self.num(), self.num()
            if c == "a":
                x += self.cx
                y += self.cy
            for px, py in arc_points(self.cx, self.cy, rx, ry, rot, large, sweep, x, y):
                self.add(px, py)
            self.cx, self.cy, self.prev = x, y, "L"
        elif c in "Zz":
            if self.cur:
                self.add(self.sx, self.sy)
            self.finish()
            self.cx, self.cy, self.prev = self.sx, self.sy, None
        else:
            raise ValueError("unsupported path command %r" % c)

    def cubic(self, x1, y1, x2, y2, x, y, steps=8):
        x0, y0 = self.cx, self.cy
        for i in range(1, steps + 1):
            t = i / steps
            u = 1 - t
            self.add(
                u * u * u * x0 + 3 * u * u * t * x1 + 3 * u * t * t * x2 + t * t * t * x,
                u * u * u * y0 + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * y,
            )
        self.cx, self.cy = x, y

    def quad(self, x1, y1, x, y, steps=6):
        x0, y0 = self.cx, self.cy
        for i in range(1, steps + 1):
            t = i / steps
            u = 1 - t
            self.add(
                u * u * x0 + 2 * u * t * x1 + t * t * x,
                u * u * y0 + 2 * u * t * y1 + t * t * y,
            )
        self.cx, self.cy = x, y


def arc_points(x1, y1, rx, ry, phi_deg, large, sweep, x2, y2):
    if rx == 0 or ry == 0 or (x1 == x2 and y1 == y2):
        return [(x2, y2)]
    phi = math.radians(phi_deg % 360)
    dx, dy = (x1 - x2) / 2, (y1 - y2) / 2
    x1p = math.cos(phi) * dx + math.sin(phi) * dy
    y1p = -math.sin(phi) * dx + math.cos(phi) * dy
    rx, ry = abs(rx), abs(ry)
    lam = (x1p * x1p) / (rx * rx) + (y1p * y1p) / (ry * ry)
    if lam > 1:
        scale = math.sqrt(lam)
        rx *= scale
        ry *= scale
    num = rx * rx * ry * ry - rx * rx * y1p * y1p - ry * ry * x1p * x1p
    den = rx * rx * y1p * y1p + ry * ry * x1p * x1p
    coef = 0.0 if den == 0 else math.sqrt(max(0.0, num / den))
    if large == sweep:
        coef = -coef
    cxp = coef * (rx * y1p / ry)
    cyp = coef * (-ry * x1p / rx)
    cx = math.cos(phi) * cxp - math.sin(phi) * cyp + (x1 + x2) / 2
    cy = math.sin(phi) * cxp + math.cos(phi) * cyp + (y1 + y2) / 2
    ux, uy = (x1p - cxp) / rx, (y1p - cyp) / ry
    vx, vy = (-x1p - cxp) / rx, (-y1p - cyp) / ry
    theta1 = math.atan2(uy, ux)
    theta2 = math.atan2(vy, vx)
    delta = theta2 - theta1
    if not sweep and delta > 0:
        delta -= 2 * math.pi
    elif sweep and delta < 0:
        delta += 2 * math.pi
    steps = max(4, int(abs(delta) / (math.pi / 16)) + 1)
    out = []
    for i in range(1, steps + 1):
        a = theta1 + delta * i / steps
        ca, sa = math.cos(a), math.sin(a)
        out.append((
            cx + math.cos(phi) * rx * ca - math.sin(phi) * ry * sa,
            cy + math.sin(phi) * rx * ca + math.cos(phi) * ry * sa,
        ))
    return out


def ellipse(cx, cy, rx, ry, steps=48):
    return [
        (cx + rx * math.cos(2 * math.pi * i / steps), cy + ry * math.sin(2 * math.pi * i / steps))
        for i in range(steps)
    ]


def visible_fill(el):
    for k, v in el.attrib.items():
        name = k.split("}")[-1]
        if name == "fill" and v.strip().lower() == "none":
            return False
        if name == "style" and re.search(r"fill\s*:\s*none", v):
            return False
    return True


def collect(el, parent_m, contours):
    tag = el.tag.split("}")[-1]
    if tag in ("defs", "title", "desc", "metadata", "style"):
        return
    m = parent_m
    for k, v in el.attrib.items():
        if k.split("}")[-1] == "transform":
            m = mul(m, parse_transform(v))
    if tag == "path":
        if not visible_fill(el):
            return
        d = ""
        for k, v in el.attrib.items():
            if k.split("}")[-1] == "d":
                d = v
        for contour in Path(d).run():
            pts = [apply(m, x, y) for x, y in contour]
            if len(pts) >= 3:
                contours.append(pts)
        return
    if tag in ("ellipse", "circle"):
        def f(name, default=0.0):
            for k, v in el.attrib.items():
                if k.split("}")[-1] == name:
                    return float(v)
            return default
        cx, cy = f("cx"), f("cy")
        if tag == "circle":
            rx = ry = f("r")
        else:
            rx, ry = f("rx"), f("ry")
        if rx > 0 and ry > 0:
            pts = [apply(m, x, y) for x, y in ellipse(cx, cy, rx, ry)]
            if visible_fill(el):
                contours.append(pts)
        return
    if tag == "rect":
        def f(name, default=0.0):
            for k, v in el.attrib.items():
                if k.split("}")[-1] == name:
                    return float(v)
            return default
        x, y, w, h = f("x"), f("y"), f("width"), f("height")
        if w > 0 and h > 0 and visible_fill(el):
            pts = [apply(m, px, py) for px, py in ((x, y), (x + w, y), (x + w, y + h), (x, y + h))]
            contours.append(pts)
        return
    for child in el:
        collect(child, m, contours)


def load_icon(path):
    root = ET.parse(path).getroot()
    contours = []
    collect(root, IDENTITY, contours)
    if not contours:
        raise ValueError("%s has no contours" % path)
    xs = [x for c in contours for x, _ in c]
    ys = [y for c in contours for _, y in c]
    minx, maxx, miny, maxy = min(xs), max(xs), min(ys), max(ys)
    cx, cy = (minx + maxx) / 2, (miny + maxy) / 2
    span = max(maxx - minx, maxy - miny)
    if span <= 0:
        raise ValueError("%s has no extent" % path)
    out = []
    for c in contours:
        flat = []
        for x, y in c:
            right = (x - cx) * 2 / span
            forward = -(y - cy) * 2 / span
            flat.extend((int(round(forward * 1000)), int(round(right * 1000))))
        if len(flat) >= 6:
            out.append(flat)
    return out


def write_go(icons):
    lines = [
        "// Code generated by scripts/flighticons/main.py from the SVGs in icons/; DO NOT EDIT.",
        "",
        "package main",
        "",
        "var flightIcons = map[string][]iconContour{",
    ]
    for name in sorted(icons):
        lines.append('\t"%s": {' % name)
        for contour in icons[name]:
            lines.append("\t\t{")
            for i in range(0, len(contour), 24):
                chunk = ", ".join(str(v) for v in contour[i:i + 24])
                lines.append("\t\t\t%s," % chunk)
            lines.append("\t\t},")
        lines.append("\t},")
    lines.append("}")
    lines.append("")
    with open(OUT, "w", encoding="utf-8") as f:
        f.write("\n".join(lines))
    points = sum(len(c) // 2 for cs in icons.values() for c in cs)
    print("wrote %s: %d icons, %d points" % (OUT, len(icons), points))


def main():
    icons = {}
    for name in sorted(os.listdir(ICON_DIR)):
        if not name.endswith(".svg"):
            continue
        key = name[:-4]
        icons[key] = load_icon(os.path.join(ICON_DIR, name))
    write_go(icons)


if __name__ == "__main__":
    try:
        main()
    except Exception as err:
        print("flighticons:", err, file=sys.stderr)
        sys.exit(1)
