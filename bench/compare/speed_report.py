#!/usr/bin/env python3
"""Writes the speed comparison of gomagi, gomu, gremlins and go-mutesting.

From the runs of bench/compare/gomu.sh in WORKDIR it writes
bench/compare/speed.json, the times and counts of each run, then from that
file bench/compare/speed-table.md, doc/images/speed-first.png and
doc/images/speed-cached.png. Given no
WORKDIR it redraws the table and the chart from speed.json alone.

Each tool runs with every kind it makes. gomagi runs twice: with all its
kinds beside gomu, which makes the most of the other tools, and with its default eleven beside
gremlins, which makes the same eleven, and go-mutesting.

Usage: python3 bench/compare/speed_report.py [WORKDIR]  (needs matplotlib)
"""

import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
DATA = ROOT / "bench/compare/speed.json"
TABLE = ROOT / "bench/compare/speed-table.md"

# The modules the README shows. zap, gin and chi, whose runs take an hour,
# are measured too but kept out until every tool has finished them.
MODULES = ["cobra", "pflag", "logrus", "mux", "toml", "uuid"]
# The column of every kind gomagi has, which --include-mutators all makes.
ALL = "gomagi, 42 kinds"
# Column, the run of each situation, and whether the tool keeps a cache.
TOOLS = [
    ("gomagi, 11 kinds", "gomagi-default-full", "gomagi-default-cached"),
    (ALL, "gomagi-full", "gomagi-cached"),
    ("gomu main, 22 kinds", "gomu-main-full", "gomu-main-cached"),
    ("gremlins 0.9.2, 11 kinds", "gremlins-full", "gremlins-cached"),
    ("go-mutesting 2.10.48, 21 kinds", "mutesting-full", None),
]
GOMAGI = {ALL, "gomagi, 11 kinds"}


def wall(path):
    for line in path.read_text().splitlines():
        if "Elapsed (wall clock)" in line:
            seconds = 0.0
            for part in line.split(": ", 1)[1].split(":"):
                seconds = seconds * 60 + float(part)
            return seconds
    return None


def counts(runs, name, run):
    """Returns the mutants of a run and how many its tests killed, or None."""
    if run.startswith("gomagi"):
        statuses = [m["status"] for f in json.loads((runs / f"{name}-{run}.json").read_text())["files"].values() for m in f["mutants"]]
        return len(statuses), sum(s in ("Killed", "Timeout") for s in statuses)
    if run.startswith("gremlins"):
        statuses = [m["status"] for f in json.loads((runs / f"{name}-{run}.json").read_text())["files"] for m in f["mutations"]]
        return len(statuses), sum(s in ("KILLED", "TIMED OUT", "RUN TIMED OUT") for s in statuses)
    if run.startswith("mutesting"):
        summary = runs / f"{name}-{run}" / "go-mutesting-summary.json"
        if not summary.exists():
            return None
        s = json.loads(summary.read_text())
        return s["totalMutantsCount"], s["killedCount"]
    report = runs / f"{name}-{run}" / "mutation-report.json"
    if not report.exists():
        return None
    r = json.loads(report.read_text())
    # gomu counts the mutants the compiler rejects, which the other tools
    # leave out before testing; they count here as no mutant.
    return r["totalMutants"] - r["statistics"]["notViable"], r["statistics"]["killed"] + r["statistics"]["timedOut"]


def measure(runs, name, run):
    d = runs / f"{name}-{run}"
    if not d.exists():
        return {"state": "not run"}
    exit_file = d / "exit.txt"
    if not exit_file.exists():
        # gomu.sh writes the exit status when the run ends; a run stopped
        # without one, as gomu was on gin when /tmp filled, did not finish.
        return {"state": "did not finish"}
    text = exit_file.read_text().strip().removeprefix("exit=")
    if not text:
        # Written empty at the start and filled at the end: gomu on gin
        # stopped in between when /tmp filled.
        return {"state": "did not finish"}
    code = int(text)
    if code == 124:
        return {"state": "over 60m"}
    if code != 0:
        return {"state": f"exit {code}"}
    got = counts(runs, name, run)
    out = {"state": "ok", "seconds": wall(d / "time.txt")}
    if got is None:
        out["state"] = "no report"
    else:
        out["mutants"], out["killed"] = got
    return out


def collect(work):
    runs = pathlib.Path(work) / "runs"
    data = {}
    for name in MODULES:
        row = {}
        for label, first, cached in TOOLS:
            if label.startswith("go-mutesting") and (runs / f"{name}-mutesting-timeout-10").exists():
                # go-mutesting stops before any mutant when the suite takes
                # longer than its ten-second limit; gomu.sh then runs it
                # with a limit ten times the suite's time.
                first = "mutesting-timeout-10"
            row[label] = {"first": measure(runs, name, first), "cached": measure(runs, name, cached) if cached else {"state": "no cache"}}
        if any(v["first"]["state"] != "not run" for v in row.values()):
            data[name] = row
    return data


def duration(s):
    if s < 60:
        return f"{s:.1f}s"
    return f"{int(s // 60)}m{int(round(s % 60)):02d}s"


def cell(m):
    if m["state"] == "no cache":
        return "no cache: repeats the first run"
    if m["state"] == "no report":
        return f"{duration(m['seconds'])} (wrote no report)"
    if m["state"] != "ok":
        return {"over 60m": "over 60m (stopped)"}.get(m["state"], m["state"])
    if m["mutants"] == 0:
        # gomu's second run tests no mutant and reports none of the first.
        return f"{duration(m['seconds'])} (no outcomes reported)"
    return f"{duration(m['seconds'])} ({m['mutants']})"


CONDITIONS = [
    "Conditions of the speed comparison:",
    "",
    "- Kinds: the kinds of mutant a tool makes in full, as Kinds of mutant counts them; gomu also makes 5 kinds and go-mutesting 7 kinds only in some places. gomu's mutants leave out those the compiler rejects, as the other tools do.",
    "- Machine: AMD Ryzen AI MAX+ 395 with 64 GB of memory, Ubuntu 26.04.1 LTS, Linux 7.0, go1.26.11.",
    "- Every run: pinned to CPUs 0-7 with taskset, four workers, one run at a time once the load average fell below 1.5, at most 60 minutes, 8 GiB of virtual memory per process and 15 GiB per run.",
    "- gomagi with 11 kinds: d16e994, the code of v0.8.0 (cobra with 56bfa6b, which differs only in progress notes). gomagi with all 42 kinds (`--include-mutators all`): f1f681e.",
    "- gomu: 15c32f9 of its main branch, every kind, --incremental=false on the first run. gremlins: 0.9.2 with all 11 kinds and --cache-dir for the second run. go-mutesting: 2.10.48 with its defaults, and --timeout-coefficient 10 where the suite outlasts its ten-second limit.",
    "- Modules: the commits named in bench/compare/gomu.sh.",
    "",
]


def table(data):
    lines = []
    for situation, title in (("first", "First run over the module"), ("cached", "Second run, nothing changed")):
        lines += [f"{title}: wall time (mutants).", ""]
        lines.append("| Module | " + " | ".join(t[0] for t in TOOLS) + " |")
        lines.append("|---|" + "---:|" * len(TOOLS))
        for name, row in data.items():
            if row["gremlins 0.9.2, 11 kinds"]["first"]["state"] == "not run":
                continue
            lines.append(f"| {name} | " + " | ".join(cell(row[t[0]][situation]) for t in TOOLS) + " |")
        lines.append("")
    lines += summary(data)
    lines += [
        "Measured on an AMD Ryzen AI MAX+ 395 with Ubuntu 26.04 and go1.26.11, each run pinned to CPUs 0-7 with four workers, one at a time and for at most 60 minutes. "
        "[Compare](https://nao1215.github.io/gomagi/compare/#speed) gives the versions, flags and limits.",
        "",
    ]
    return "\n".join(lines)


def ratios(data, slow, fast, situation):
    """Returns how many times as long slow took as fast, where both ran."""
    out = []
    for row in data.values():
        a, b = row[slow][situation], row[fast][situation]
        if a["state"] == "ok" and b["state"] == "ok" and a.get("mutants") and b["seconds"] > 0:
            out.append(a["seconds"] / b["seconds"])
    return out


def span(rs):
    return f"{min(rs):.1f}x to {max(rs):.0f}x" if max(rs) >= 10 else f"{min(rs):.1f}x to {max(rs):.1f}x"


def summary(data):
    """States what the charts show, in numbers the tables hold."""
    shown = {n: r for n, r in data.items() if r["gremlins 0.9.2, 11 kinds"]["first"]["state"] != "not run"}
    g11, gall = "gomagi, 11 kinds", ALL
    fastest = all(
        min((r[t]["first"].get("seconds") or float("inf")) for t in r if t != g11) > r[g11]["first"]["seconds"]
        for r in shown.values()
    )
    lines = []
    if fastest:
        lines.append(f"gomagi with its 11 default kinds took the least time of every tool on all {len(shown)} modules.")
    def times(tool, situation):
        ts = [r[tool][situation]["seconds"] for r in shown.values() if r[tool][situation]["state"] == "ok"]
        low, high = duration(min(ts)), duration(max(ts))
        return low if low == high else f"{low} to {high}"

    lines.append(
        f"With the same 11 kinds it was {span(ratios(shown, 'gremlins 0.9.2, 11 kinds', g11, 'first'))} faster than gremlins on a first run, "
        f"and with all 42 kinds {span(ratios(shown, 'gomu main, 22 kinds', gall, 'first'))} faster than gomu. "
        f"On a second run gomagi took {times(g11, 'cached')} with 11 kinds and {times(gall, 'cached')} with 42. "
        f"gremlins took {times('gremlins 0.9.2, 11 kinds', 'cached')}, since it tests every killed mutant again, "
        f"and go-mutesting, which has no cache, took as long as its first run."
    )
    return [" ".join(lines), ""]


REPOS = {
    "cobra": "spf13/cobra", "pflag": "spf13/pflag", "logrus": "sirupsen/logrus", "mux": "gorilla/mux",
    "toml": "BurntSushi/toml", "uuid": "google/uuid", "zap": "uber-go/zap", "gin": "gin-gonic/gin", "chi": "go-chi/chi",
}
CHARTS = {"first": ROOT / "doc/images/speed-first.png", "cached": ROOT / "doc/images/speed-cached.png"}


def shown(data, name, tool, situation):
    """Returns the run to draw, a tool without a cache repeating its first."""
    m = data[name][tool][situation]
    if m["state"] == "no cache":
        m = dict(data[name][tool]["first"], again=True)
    return m


def chart(data, situation, title):
    import matplotlib

    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    # gomagi in a strong blue, the other tools in a quiet gray.
    blue, gray = "#1f6feb", "#b4b4b4"
    order = [t[0] for t in TOOLS]
    # A module whose runs of gremlins have not happened yet waits for them.
    names = [n for n, row in data.items() if row["gremlins 0.9.2, 11 kinds"]["first"]["state"] != "not run"]
    cols = 1
    rows = (len(names) + cols - 1) // cols
    fig, axes = plt.subplots(rows, cols, figsize=(10, 0.9 + 2.3 * rows), dpi=150, squeeze=False)
    for ax in axes.flat[len(names):]:
        ax.axis("off")
    for ax, name in zip(axes.flat, names):
        runs = [shown(data, name, t, situation) for t in order]
        top = max((m.get("seconds") or 0) for m in runs) or 1
        unit, scale = ("seconds", 1) if top < 120 else ("minutes", 60)
        for y, (tool, m) in enumerate(zip(order, runs)):
            strong = tool in GOMAGI
            if m["state"] == "ok":
                ax.barh(y, m["seconds"] / scale, 0.7, color=blue if strong else gray)
                if m.get("again"):
                    text = f"no cache: repeats the first run, {duration(m['seconds'])}"
                elif m["mutants"] == 0:
                    text = f"{duration(m['seconds'])}, no outcomes reported"
                else:
                    text = f"{duration(m['seconds'])}, {m['mutants']} mutants"
            elif m["state"] == "no report":
                text = f"{duration(m['seconds'])}, wrote no report"
            else:
                text = {"over 60m": "over 60m (stopped)"}.get(m["state"], m["state"])
            ax.text((m.get("seconds") or 0) / scale + top / scale * 0.02, y, text, va="center", fontsize=8.5,
                    color=blue if strong else "#444444", fontweight="bold" if strong else "normal")
        ax.set_yticks(range(len(order)), order, fontsize=9)
        for label, tool in zip(ax.get_yticklabels(), order):
            if tool in GOMAGI:
                label.set_color(blue)
                label.set_fontweight("bold")
        ax.set_ylim(len(order) - 0.5, -0.5)
        ax.set_xlim(0, top / scale * 1.6)
        ax.set_title(REPOS.get(name, name), loc="left", fontsize=12, fontweight="bold")
        ax.set_xlabel(unit, color="#666666", fontsize=8)
        ax.grid(axis="x", color="#e6e6e6", linewidth=0.8)
        ax.set_axisbelow(True)
        for side in ("top", "right"):
            ax.spines[side].set_visible(False)
        ax.tick_params(axis="y", length=0)
        ax.tick_params(axis="x", colors="#666666", labelsize=8)
    fig.suptitle(title, x=0.01, ha="left", fontsize=14, fontweight="bold")
    fig.text(0.01, 0.005, "Wall time; a shorter bar is faster. The README gives the conditions under the table.", fontsize=8, color="#666666")
    fig.tight_layout(rect=(0, 0.01, 1, 0.985), h_pad=2.2)
    fig.savefig(CHARTS[situation], facecolor="white")


def main():
    if len(sys.argv) > 1:
        DATA.write_text(json.dumps(collect(sys.argv[1]), indent=1) + "\n")
    data = json.loads(DATA.read_text())
    TABLE.write_text(table(data))
    (ROOT / "bench/compare/speed-conditions.md").write_text("\n".join(CONDITIONS))
    chart(data, "first", "First run over the module, no cache")
    chart(data, "cached", "Second run with the cache of the first, nothing changed")
    print(TABLE, *CHARTS.values())


if __name__ == "__main__":
    main()
