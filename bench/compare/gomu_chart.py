#!/usr/bin/env python3
"""Draws doc/images/speed-gomu.png from the tables of bench/compare/gomu.md.

Two panels share the modules: the first run over each module in minutes and
the second run, nothing changed, in seconds. A gomu run stopped at the
60-minute limit has a hatched bar to the limit; one that did not finish
otherwise or wrote no report has no bar and says why instead.

Usage: python3 bench/compare/gomu_chart.py  (needs matplotlib)
"""

import pathlib
import re

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt  # noqa: E402

ROOT = pathlib.Path(__file__).resolve().parents[2]
# gomagi in a strong color, the tool it is compared with in a quiet gray.
GOMAGI, GOMU = "#1f6feb", "#c4c4c4"
TEXT, MUTED, GRID = "#191919", "#666666", "#e6e6e6"


def seconds(cell):
    """Returns the seconds of a cell such as '1m25s (...)', or None."""
    m = re.match(r"\s*(?:(\d+)m)?(?:([\d.]+)s)?\s*\(\d+ mutants", cell)
    if not m or not (m.group(1) or m.group(2)):
        return None
    return int(m.group(1) or 0) * 60 + float(m.group(2) or 0)


def label(s):
    if s < 60:
        return f"{s:.1f}s"
    return f"{int(s // 60)}m{int(round(s % 60)):02d}s"


def read():
    rows, module = {}, None
    for line in (ROOT / "bench/compare/gomu.md").read_text().splitlines():
        if line.startswith("### "):
            module = line[4:].strip()
            rows[module] = {}
        elif module and line.startswith("| ") and not line.startswith("| Situation"):
            cells = [c.strip() for c in line.strip("|").split("|")]
            if cells[0] in ("first run over the module", "second run, nothing changed"):
                rows[module][cells[0]] = (seconds(cells[1]), seconds(cells[2]), cells[2])
    return rows


def times(u, g):
    """Rounds u over g as the tables of gomu.md do."""
    r = u / g
    return f"{r:.1f}x" if r < 10 else f"{r:.0f}x"


def why(cell):
    if "stopped" in cell:
        return "gomu stopped at 60m"
    if "did not finish" in cell:
        return "gomu did not finish"
    if "no report" in cell:
        return "gomu wrote no report"
    return "gomu not run"


def panel(ax, rows, situation, scale, unit, title):
    names = list(rows)
    y = range(len(names))
    h = 0.36
    top = max(max(v for v in rows[n][situation][:2] if v) for n in names) / scale
    stopped = situation == "first run over the module"
    if stopped:
        top = max(top, 3600 / scale)
    for i, n in enumerate(names):
        g, u, cell = rows[n][situation]
        ax.barh(i - h / 2, g / scale, h, color=GOMAGI)
        ax.text(g / scale + top * 0.01, i - h / 2, label(g), va="center", fontsize=8.5, color=GOMAGI, fontweight="bold")
        if u is None and stopped and "stopped" in cell:
            # gomu ran until the limit: the bar reaches it, hatched.
            ax.barh(i + h / 2, 3600 / scale, h, color="white", edgecolor=GOMU, hatch="///", linewidth=1)
            ax.text(3600 / scale + top * 0.01, i + h / 2, "over 60m (stopped)", va="center", fontsize=8.5, color=TEXT)
            continue
        if u is None:
            ax.text(top * 0.01, i + h / 2, why(cell), va="center", fontsize=8.5, color=MUTED, style="italic")
            continue
        ax.barh(i + h / 2, u / scale, h, color=GOMU)
        ax.text(u / scale + top * 0.01, i + h / 2, f"{label(u)}  ({times(u, g)})", va="center", fontsize=8.5, color=TEXT)
    ax.set_yticks(list(y), names, fontsize=10, color=TEXT)
    ax.invert_yaxis()
    ax.set_xlim(0, top * 1.3)
    ax.set_xlabel(unit, color=MUTED, fontsize=9)
    ax.set_title(title, loc="left", fontsize=11, color=TEXT)
    ax.grid(axis="x", color=GRID, linewidth=0.8)
    ax.set_axisbelow(True)
    for side in ("top", "right", "left"):
        ax.spines[side].set_visible(False)
    ax.spines["bottom"].set_color(GRID)
    ax.tick_params(axis="x", colors=MUTED, labelsize=8.5)
    ax.tick_params(axis="y", length=0)


def main():
    # The sections without a table, such as the one on gin, have no rows.
    situations = ("first run over the module", "second run, nothing changed")
    rows = {m: r for m, r in read().items() if all(s in r for s in situations)}
    fig, (first, cached) = plt.subplots(1, 2, figsize=(11, 5.2), dpi=150)
    panel(first, rows, "first run over the module", 60, "minutes", "First run over the module")
    panel(cached, rows, "second run, nothing changed", 1, "seconds", "Second run, nothing changed")
    handles = [plt.Rectangle((0, 0), 1, 1, color=c) for c in (GOMAGI, GOMU)]
    fig.legend(handles, ["gomagi", "gomu (main, 15c32f9)"], loc="upper right", ncol=2, frameon=False, fontsize=9.5)
    fig.text(0.01, 0.01, "Four workers on CPUs 0-7, one run at a time; bench/compare/gomu.md has the conditions. (Nx) is gomu's time over gomagi's.", fontsize=8, color=MUTED)
    fig.tight_layout(rect=(0, 0.03, 1, 0.94))
    out = ROOT / "doc/images/speed-gomu.png"
    fig.savefig(out, facecolor="white")
    print(out)


if __name__ == "__main__":
    main()
