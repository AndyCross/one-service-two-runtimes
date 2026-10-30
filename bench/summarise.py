#!/usr/bin/env python3
"""Fold the per-target files in results/ into results/summary.csv."""
import csv, json, statistics, sys
from pathlib import Path

R = Path(__file__).resolve().parent.parent / "results"
TARGETS = ["go", "dotnet", "dotnet-aot"]
rows = []
for t in TARGETS:
    # Three load runs; the middle one by request rate is the row, the others
    # give the range.
    runs = sorted((json.loads(p.read_text()) for p in sorted(R.glob(f"{t}-load-*.json"))),
                  key=lambda k: k["rate"])
    mid = runs[len(runs) // 2]
    cold = list(csv.DictReader((R / f"{t}-coldstart.csv").open()))
    meta = dict(l.split("=", 1) for l in (R / f"{t}-meta.txt").read_text().split("\n") if "=" in l)
    med = lambda k: statistics.median(float(r[k]) for r in cold)
    rows.append({
        "target": t,
        "toolchain": meta["toolchain"],
        "req_per_s": round(mid["rate"], 0),
        "req_per_s_min": round(runs[0]["rate"], 0),
        "req_per_s_max": round(runs[-1]["rate"], 0),
        "p50_ms": round(mid["med"], 2),
        "p90_ms": round(mid["p90"], 2),
        "p99_ms": round(mid["p99"], 2),
        "max_ms": round(mid["max"], 1),
        "failed": mid["failed"],
        "cpu_pct_p90": meta["cpu_pct"],
        "idle_rss_mb": meta["idle_mb"],
        "loaded_rss_mb": meta["loaded_mb"],
        "ready_ms": round(med("ready_ms"), 1),
        "first_order_ms": round(med("first_order_ms"), 1),
        "image_mb": meta["image_mb"],
        "image_unpacked_mb": meta["image_unpacked_mb"],
        "artefact_mb": meta["artefact_mb"],
        "build_s": meta["build_s"],
        "lines": meta["lines"],
    })
with (R / "summary.csv").open("w", newline="") as f:
    w = csv.DictWriter(f, fieldnames=rows[0].keys())
    w.writeheader(); w.writerows(rows)
for r in rows: print(r)
