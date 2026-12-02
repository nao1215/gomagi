#!/usr/bin/env python3
"""Compares the parallel verdicts of bench/accuracy/accuracy.sh with the
serial ones and prints a Markdown table per module.

Usage: bench/accuracy/confusion.py WORKDIR

A mutant counts as detected when it is Killed or Timeout. The two serial
runs are the reference: a mutant they agree on has a reference verdict, and
the mutants they disagree on are noise, left out of the comparison and
counted on their own. A false kill is a parallel run detecting a mutant the
reference lets live, which inflates the score; a false live is the reverse.
"""

import json
import pathlib
import sys

DETECTED = {"Killed", "Timeout"}
JUDGED = DETECTED | {"Survived"}


def verdicts(report):
    out = {}
    for name, f in json.loads(report.read_text())["files"].items():
        for m in f["mutants"]:
            start = m["location"]["start"]
            key = (name, start["line"], start["column"], m["mutatorName"], m.get("replacement"))
            out[key] = (m["status"], tuple(m.get("killedBy") or ()))
    return out


def main():
    work = pathlib.Path(sys.argv[1])
    print("| Module | Mutants | Serial noise | Run | False kills | False lives | Precision | Recall |")
    print("| --- | ---: | ---: | --- | ---: | ---: | ---: | ---: |")
    details = []
    for module in sorted((work / "runs").iterdir()):
        runs = {}
        for run in ("serial-1", "serial-2", "parallel-1", "parallel-2"):
            report = module / run / "report.json"
            if report.exists():
                runs[run] = verdicts(report)
        if "serial-1" not in runs or "serial-2" not in runs:
            continue
        a, b = runs["serial-1"], runs["serial-2"]
        judged = [k for k in a if a[k][0] in JUDGED and k in b and b[k][0] in JUDGED]
        noise = [k for k in judged if (a[k][0] in DETECTED) != (b[k][0] in DETECTED)]
        reference = {k: a[k][0] in DETECTED for k in judged if k not in noise}
        for run in ("parallel-1", "parallel-2"):
            if run not in runs:
                continue
            p = runs[run]
            tp = fp = fn = 0
            for k, detected in reference.items():
                got = p.get(k, ("MISSING", ()))
                hit = got[0] in DETECTED
                if hit and detected:
                    tp += 1
                elif hit:
                    fp += 1
                    details.append(f"{module.name} {run} false kill {k[0]}:{k[1]}:{k[2]} {k[3]} by {', '.join(got[1]) or got[0]}")
                elif detected:
                    fn += 1
                    details.append(f"{module.name} {run} false live {k[0]}:{k[1]}:{k[2]} {k[3]} ({got[0]})")
            precision = tp / (tp + fp) if tp + fp else 1.0
            recall = tp / (tp + fn) if tp + fn else 1.0
            print(f"| {module.name} | {len(reference)} | {len(noise)} | {run} | {fp} | {fn} | {precision:.4f} | {recall:.4f} |")
        for k in noise:
            details.append(f"{module.name} serial noise {k[0]}:{k[1]}:{k[2]} {k[3]} ({a[k][0]} then {b[k][0]})")
    if details:
        print()
        for line in details:
            print(f"- {line}")


if __name__ == "__main__":
    main()
