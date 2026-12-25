"""Summarize CI results. Missing mandatory integration tests fail the job."""
import collections
import json
from pathlib import Path
import re
import statistics
import sys


def tests(path):
    passed = set()
    skipped = []
    for line in path.open(encoding="utf-8"):
        item = json.loads(line)
        if not item.get("Test"):
            continue
        case = item["Package"].rsplit("/", 1)[-1] + "/" + item["Test"]
        if item["Action"] == "pass":
            passed.add(case)
        elif item["Action"] == "skip":
            skipped.append(case)
    required = {"model/TestRedisRelayBatchWriter", "model/TestRedisIndependentAdmissionClients"}
    for dialect in ("sqlite", "mysql", "postgres"):
        for case in ("funding", "payment"):
            required.add(f"model/TestLedgerDialects/{dialect}/{case}")
    if required - passed:
        raise SystemExit(f"Missing integration results: {sorted(required - passed)}")
    print(f"### Go tests including subtests\n\n{len(passed)} passed, {len(skipped)} skipped.")
    if skipped:
        print("\nSkipped", ", ".join(skipped))
    print("\n### Cross-package coverage\n\n```")
    print(path.with_name("coverage.txt").read_text(encoding="utf-8").strip())
    print("```")


def benchmarks(path):
    samples = collections.defaultdict(list)
    cpu = ""
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        if line.startswith("cpu:"):
            cpu = line[4:].strip()
        # Logging may separate the benchmark name from the measured values.
        if " SQL/op" in line and " first-byte-p95-us" in line:
            name = "RelayRound"
        elif line.startswith("BenchmarkResponsesPreparation/") and " ns/op" in line:
            name = re.sub(r"-\d+$", "", line.split()[0]).removeprefix("BenchmarkResponsesPreparation/")
        else:
            continue
        for value, unit in re.findall(r"([0-9.]+)\s+(ns/op|B/op|allocs/op|SQL/op|first-byte-p95-us|prepare-p95-us)\b", line):
            samples[f"{name} {unit}"].append(float(value))
    required = {"2MB/native_pipeline ns/op", "6MB/native_pipeline ns/op",
                "RelayRound prepare-p95-us", "RelayRound first-byte-p95-us",
                "RelayRound SQL/op", "RelayRound B/op"}
    if any(len(samples[k]) != 3 for k in required):
        raise SystemExit("Incomplete benchmark samples")
    current = {key: statistics.median(values) for key, values in samples.items()}
    baseline = path.with_name("baseline.json")
    previous = json.loads(baseline.read_text(encoding="utf-8")) if baseline.exists() else {}
    print(f"### Benchmark medians on {cpu}\n")
    print("| Metric | Median | Change from nightly |\n|---|---:|---:|")
    for key, value in sorted(current.items()):
        before = previous.get("metrics", {}).get(key)
        change = "—"
        if before and cpu and previous.get("cpu") == cpu:
            change = f"{(value / before - 1):+.1%}"
        print(f"| {key} | {value:g} | {change} |")
    baseline.write_text(json.dumps({"cpu": cpu, "metrics": current}, indent=2), encoding="utf-8")


if __name__ == "__main__":
    {"tests": tests, "bench": benchmarks}[sys.argv[1]](Path(sys.argv[2]))
