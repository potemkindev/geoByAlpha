"""Verify the word-prefix binary against GeoNames and benchmark both Go snapshots."""

import argparse
import json
from pathlib import Path
import random
import runpy
import shutil
import sqlite3
import subprocess
import tempfile
import time
import unicodedata


common = runpy.run_path(str(Path(__file__).with_name("compare-engines.py")))
server = common["server"]
p95 = common["p95"]
rss = common["rss"]
snapshot_id = common["snapshot_id"]

CIS = "AM AZ BY KZ KG MD TJ TM UZ".split()
NYC = 5128581
SPB = 498817
EXAMPLES = {
    "new": NYC,
    "yor": NYC,
    "new yo": NYC,
    "new" + "-" * 80 + "yo": NYC,
    "санк": SPB,
    "Пете": SPB,
    "Питер": SPB,
    "санкт пете": SPB,
    "санкт‑пете": SPB,
}
QUERIES = ("new", "yor", "new yo", "санк", "Пете", "Питер", "санкт пете", "вл", "sa", "san", "етер")


def normalize(raw):
    text = unicodedata.normalize("NFKC", raw).casefold().replace("ё", "е")
    return " ".join("".join(" " if unicodedata.category(ch) == "Pd" else ch for ch in text).split())


def load_names(path):
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as db:
        return [
            (place_id, name, normalize(key), country, population)
            for place_id, name, key, country, population in db.execute(
                "SELECT n.geoname_id, n.name, n.normalized, p.country_code, p.population "
                "FROM place_names n JOIN places p USING(geoname_id) ORDER BY n.name_id"
            )
        ]


def expected(names, raw, limit, country="", home="RU", cis=CIS):
    query = normalize(raw)
    at_boundary = " " + query
    by_place = {}
    for place_id, name, key, code, population in names:
        if country and code != country:
            continue
        if key == query:
            quality = 0
        elif key.startswith(query):
            quality = 1
        elif at_boundary in key:
            quality = 2
        else:
            continue
        group = 0 if code == home else (1 if code in cis else 2)
        record = (group, -population, quality, place_id, name)
        if place_id not in by_place or record < by_place[place_id]:
            by_place[place_id] = record
    return [(place_id, name) for _, _, _, place_id, name in sorted(by_place.values())[:limit]]


def results(get, query, limit=10, **extra):
    status, body = get("/v1/search", q=query, limit=limit, **extra)
    assert status == 200, (query, status, body)
    return body["results"]


def check(names, get, q, limit=10, country="", home="RU", cis=CIS):
    actual = results(get, q, limit, country=country)
    values = [(p["geoname_id"], p["matched_name"]) for p in actual]
    correct = expected(names, q, limit, country, home, cis)
    assert values == correct, (q, limit, country, values[:5], correct[:5])
    return actual


def observe(args):
    legacy = args.legacy.resolve()
    word_prefix = args.word_prefix.resolve()
    names = load_names(args.db.resolve())
    picked = random.Random(726).sample(names, min(len(names), args.sample))
    random_queries = []
    for _, _, key, _, _ in picked:
        # Test prefixes of later words and literal multiword fragments.
        suffix = key.split(" ", 1)[-1][:5].rstrip()
        if len(suffix) >= 2:
            random_queries.append(suffix)

    with tempfile.TemporaryDirectory(prefix="geo-word-compare-") as temporary:
        root = Path(temporary)
        prev = root / "substring"
        word = root / "word"
        prev.mkdir()
        word.mkdir()
        embedded_exe = word / word_prefix.name
        shutil.copy2(word_prefix, embedded_exe)
        version = json.loads(subprocess.check_output([embedded_exe, "version"], cwd=word))
        assert version["format_version"] == 2 and version["engine"] == "go-embedded-word-prefix", version
        assert version["snapshot_id"] == snapshot_id(version["sources"]), version
        checked = 0
        with server(legacy, prev, None) as (old, old_start, old_pid), \
                server(embedded_exe, word, None) as (new, new_start, new_pid):
            assert new("/v1/meta") == (200, version)
            old_meta = old("/v1/meta")[1]
            for field in ("snapshot_id", "sources", "place_count", "search_name_count"):
                assert old_meta[field] == version[field], (field, old_meta[field], version[field])
            for query, place_id in EXAMPLES.items():
                cards = check(names, new, query)
                card = next((p for p in cards if p["geoname_id"] == place_id), None)
                assert card is not None, (query, place_id, cards)
                if place_id == SPB:
                    assert card["name"] == "Санкт-Петербург", card
                else:
                    assert "New York" in card["name"], card
                checked += 1
            assert SPB not in [p["geoname_id"] for p in check(names, new, "етер", 50)]
            assert SPB in [p["geoname_id"] for p in results(old, "етер", 50)]
            assert new("/v1/places/498817", lang="ru") == old("/v1/places/498817", lang="ru")
            assert new("/v1/search", q="а") == (400, {"code": "invalid_request"})
            checked += 3
            for query in random_queries:
                check(names, new, query)
                checked += 1
            for query, country in (("yor", "US"), ("Пете", "RU"), ("sa", "KZ"), ("new", "US")):
                check(names, new, query, 50, country)
                checked += 1
            for _ in range(4):
                for query in QUERIES:
                    for get in (old, new):
                        results(get, query)
            timers = [{query: [] for query in QUERIES} for _ in range(2)]
            backends = (old, new)
            for turn in range(args.rounds):
                for query in QUERIES:
                    for index in ((0, 1) if turn % 2 == 0 else (1, 0)):
                        before = time.perf_counter()
                        results(backends[index], query)
                        timers[index][query].append(time.perf_counter() - before)

            def measure(index, binary, startup, pid):
                return {
                    "disk_bytes": binary.stat().st_size, "startup_ms": round(startup, 3),
                    "rss_bytes": rss(pid),
                    "p95_ms": p95([value for values in timers[index].values() for value in values]),
                    "p95_by_query_ms": {q: p95(times) for q, times in timers[index].items()},
                }

            summary = {
                "snapshot_id": version["snapshot_id"], "format_version": version["format_version"],
                "requests_per_engine": len(QUERIES) * args.rounds,
                "substring": measure(0, legacy, old_start, old_pid),
                "word_prefix": measure(1, embedded_exe, new_start, new_pid),
            }
        ranking = '\n[ranking]\nhome_country = "US"\ncis_country_codes = ["CA", "RU", "US"]\n'
        with server(embedded_exe, word, None, ranking) as (new, _, _):
            for q in ("sa", "san", "new", "yor"):
                check(names, new, q, 50, home="US", cis=["CA", "RU", "US"])
                checked += 1
        assert list(word.iterdir()) == [embedded_exe]
        summary["behavior_checks"] = checked
        return summary


if __name__ == "__main__":
    project = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--legacy", type=Path, default=project / "bin/geo-by-alpha-embedded")
    parser.add_argument("--word-prefix", type=Path, default=project / "bin/geo-by-alpha-embedded-prefix")
    parser.add_argument("--db", type=Path, default=project / "data/geo.sqlite")
    parser.add_argument("--rounds", type=int, default=40)
    parser.add_argument("--sample", type=int, default=35)
    options = parser.parse_args()
    if options.rounds < 1 or options.sample < 0:
        parser.error("rounds must be positive and sample must be nonnegative")
    print(json.dumps(observe(options), ensure_ascii=False, indent=2))
