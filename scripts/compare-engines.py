"""Compare the two geo-by-alpha executables over local HTTP."""

import argparse
from contextlib import contextmanager
import hashlib
import http.client
import json
import math
from pathlib import Path
import random
import shutil
import socket
import sqlite3
import subprocess
import tempfile
import time
from urllib.parse import urlencode


QUERIES = ("вл", "vl", "мо", "mo", "sa", "дивосток", "burg", "mos", "san", "ing", "new")


@contextmanager
def server(binary, work, db_path, ranking=""):
    with socket.socket() as reservation:
        reservation.bind(("127.0.0.1", 0))
        port = reservation.getsockname()[1]
    config = work.parent / (work.name + ".toml")
    config.write_text(
        f'[http]\nlisten = "127.0.0.1:{port}"\n'
        + (f'[index]\npath = {json.dumps(str(db_path))}\n' if db_path else "")
        + ranking
    )
    started = time.perf_counter()
    process = subprocess.Popen(
        (str(binary), "serve", "--config", str(config)),
        cwd=work, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True,
    )
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=3)

    def get(path, **parameters):
        if parameters:
            path += "?" + urlencode(parameters)
        connection.request("GET", path)
        result = connection.getresponse()
        return result.status, json.loads(result.read())

    try:
        for _ in range(500):
            if process.poll() is not None:
                raise RuntimeError(process.stderr.read())
            try:
                if get("/healthz") == (200, {"status": "ok"}):
                    break
            except (ConnectionError, OSError):
                connection.close()
                time.sleep(0.002)
        else:
            raise RuntimeError(f"{binary.name} did not become ready")
        yield get, (time.perf_counter() - started) * 1000, process.pid
    finally:
        connection.close()
        if process.poll() is None:
            process.terminate()
        try:
            process.wait(timeout=6)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
        process.stderr.close()


def sample_queries(path, count):
    rng = random.Random(601)
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as db:
        max_id = db.execute("SELECT max(name_id) FROM place_names").fetchone()[0]
        for alias_id in rng.sample(range(1, max_id + 1), min(count, max_id)):
            row = db.execute("SELECT normalized FROM place_names WHERE name_id = ?", (alias_id,)).fetchone()
            if not row or len(row[0]) < 2:
                continue
            name = row[0]
            length = min(len(name), rng.choice((2, 3, 4, 7, len(name))))
            offset = 0 if length < 3 else rng.randrange(len(name) - length + 1)
            if len(query := name[offset:offset + length].strip()) >= 2:
                yield query


def snapshot_id(sources):
    pairs = "".join(f"{name}\0{value}\n" for name, value in sorted(sources.items()))
    return hashlib.sha256(pairs.encode()).hexdigest()


def rss(pid):
    rows = Path(f"/proc/{pid}/status").read_text().splitlines()
    return int(next(line.split()[1] for line in rows if line.startswith("VmRSS:"))) * 1024


def p95(times):
    return round(sorted(times)[math.ceil(len(times) * 0.95) - 1] * 1000, 3)


def expect_same(sqlite, embedded, path, **parameters):
    left = sqlite(path, **parameters)
    right = embedded(path, **parameters)
    if left != right:
        raise AssertionError((path, parameters, repr(left)[:1200], repr(right)[:1200]))
    return left


def compare(args):
    sqlite_bin, sqlite_db, embedded_bin = (path.resolve() for path in (args.sqlite, args.db, args.embedded))
    cases = [
        ("/v1/search", {"q": q, "limit": limit})
        for q in QUERIES for limit in (1, 10, 50)
    ]
    cases.extend(("/v1/search", {"q": q}) for q in sample_queries(sqlite_db, args.sample))
    cases.extend(("/v1/search", {"q": q, "country": country, "lang": lang})
                 for q, country, lang in (("vl", "RU", "ru"), ("вл", "RU", "en"), ("sa", "US", "ru"), ("san", "KZ", "en")))
    cases.extend(("/v1/search", {"q": q, **extra}) for q, extra in (
        ("в", {}), ("x\0x", {}), ("xyz", {"lang": "fr"}), ("sa", {"limit": 51}),
        ("sa", {"country": "us"}), ('a"b', {}), ("a_b", {}), ("a*b", {}), ("zzzxxyyy", {}),
    ))
    cases.extend(("/v1/places/" + str(place_id), {"lang": lang})
                 for place_id in (473247, 2013348, 4044012, 461835, 999999999, 0)
                 for lang in ("ru", "en"))
    cases.append(("/healthz", {}))

    with tempfile.TemporaryDirectory(prefix="geo-compare-") as directory:
        root = Path(directory)
        sqlite_work = root / "sqlite"
        standalone = root / "embedded"
        sqlite_work.mkdir()
        standalone.mkdir()
        isolated_bin = standalone / "geo-by-alpha-embedded"
        shutil.copy2(embedded_bin, isolated_bin)
        version = json.loads(subprocess.check_output([isolated_bin, "version"], cwd=standalone))
        with server(sqlite_bin, sqlite_work, sqlite_db) as (sql, sql_start, sql_pid), \
                server(isolated_bin, standalone, None) as (go, go_start, go_pid):
            left = sql("/v1/meta")
            right = go("/v1/meta")
            assert left[0] == right[0] == 200
            assert right[1] == left[1] | {
                "engine": "go-embedded", "format_version": 1, "snapshot_id": snapshot_id(left[1]["sources"]),
            }
            assert right[1] == version
            for path, parameters in cases:
                expect_same(sql, go, path, **parameters)
            for _ in range(4):
                for query in QUERIES:
                    sql("/v1/search", q=query)
                    go("/v1/search", q=query)
            timers = [{query: [] for query in QUERIES} for _ in range(2)]
            backends = (sql, go)
            for turn in range(args.rounds):
                order = (0, 1) if turn % 2 == 0 else (1, 0)
                for query in QUERIES:
                    for index in order:
                        before = time.perf_counter()
                        status, _ = backends[index]("/v1/search", q=query)
                        timers[index][query].append(time.perf_counter() - before)
                        assert status == 200
            def measures(index, start, pid, size):
                return {
                    "disk_bytes": size, "rss_bytes": rss(pid), "startup_ms": round(start, 3),
                    "p95_ms": p95([value for values in timers[index].values() for value in values]),
                    "p95_by_query_ms": {q: p95(times) for q, times in timers[index].items()},
                }
            result = {
                "snapshot_id": version["snapshot_id"], "format_version": version["format_version"],
                "comparisons": len(cases), "requests_per_engine": len(QUERIES) * args.rounds,
                "sqlite": measures(0, sql_start, sql_pid, sqlite_bin.stat().st_size + sqlite_db.stat().st_size),
                "embedded": measures(1, go_start, go_pid, embedded_bin.stat().st_size),
            }
        ranking = '\n[ranking]\nhome_country = "US"\ncis_country_codes = ["CA", "RU", "US"]\n'
        with server(sqlite_bin, sqlite_work, sqlite_db, ranking) as (sql, _, _), \
                server(isolated_bin, standalone, None, ranking) as (go, _, _):
            for q in ("sa", "san", "вл", "mo", "mos"):
                expect_same(sql, go, "/v1/search", q=q, limit=50)
            result["comparisons"] += 5
        assert list(standalone.iterdir()) == [isolated_bin]
    return result


if __name__ == "__main__":
    root = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sqlite", type=Path, default=root / "bin/geo-by-alpha")
    parser.add_argument("--db", type=Path, default=root / "data/geo.sqlite")
    parser.add_argument("--embedded", type=Path, default=root / "bin/geo-by-alpha-embedded")
    parser.add_argument("--rounds", type=int, default=40)
    parser.add_argument("--sample", type=int, default=275)
    args = parser.parse_args()
    if args.rounds < 1 or args.sample < 0:
        parser.error("rounds must be positive and sample must be nonnegative")
    print(json.dumps(compare(args), ensure_ascii=False, indent=2))
