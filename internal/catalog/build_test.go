package catalog

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func fixture(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	files := map[string]string{
		"cities500.zip":        "1\tВладимир\tVladimir\t\t56.1\t40.4\tP\tPPLA\tRU\t\t83\t\t\t\t300000\t\t\tEurope/Moscow\t2020-01-01\n2\tGone\tGone\t\t1\t2\tP\tPPLQ\tRU\t\t83\t\t\t\t0\t\t\t\t2020-01-01\n",
		"alternateNamesV2.zip": "1\t1\tru\tВладимер\t\t\t\t\t\t\n2\t1\tru\tВладимир\t1\t\t\t\t\t\n3\t1\ten-US\tVladimir City\t1\t\t\t\t\t\n4\t1\ten\tVladimir\t1\t\t\t\t\t\n5\t1\tru\tСтарое\t\t\t1\t\t\t\n6\t99\tru\tРоссия\t1\t\t\t\t\t\n7\t98\tru\tВладимирская область\t1\t\t\t\t\t\n8\t1\tru\tИсторическое\t\t\t\t1\t\n9\t1\tru\tАльтернативное\t1\t\t1\t\t\t\n10\t99\ten\tNickname\t1\t\t1\t\t\t\n",
		"countryInfo.txt":      "RU\tRUS\t643\tRS\tRussia\tMoscow\t0\t0\tEU\t.ru\tRUB\tRuble\t7\t\t\tru\t99\t\t\n",
		"admin1CodesASCII.txt": "RU.83\tVladimir Oblast\tVladimir Oblast\t98\n",
	}
	for name, content := range files {
		p := filepath.Join(d, name)
		if strings.HasSuffix(name, ".zip") {
			f, e := os.Create(p)
			if e != nil {
				t.Fatal(e)
			}
			z := zip.NewWriter(f)
			w, e := z.Create(strings.TrimSuffix(name, ".zip") + ".txt")
			if e != nil {
				t.Fatal(e)
			}
			_, e = w.Write([]byte(content))
			if e != nil {
				t.Fatal(e)
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			if e = f.Close(); e != nil {
				t.Fatal(e)
			}
		} else if e := os.WriteFile(p, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return d
}
func TestBuildSnapshot(t *testing.T) {
	d := fixture(t)
	out := filepath.Join(t.TempDir(), "db.sqlite")
	m, e := Build(context.Background(), d, out)
	if e != nil {
		t.Fatal(e)
	}
	if m.PlaceCount != 1 || m.Excluded["PPLQ"] != 1 || len(m.Sources) != 4 {
		t.Fatalf("metadata: %+v", m)
	}
	db, e := sql.Open("sqlite", out)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var ru, en, country, region string
	e = db.QueryRow(`SELECT p.name_ru,p.name_en,c.name_ru,r.name_ru FROM places p JOIN countries c ON c.code=p.country_code JOIN regions r ON r.code=p.region_code WHERE p.geoname_id=1`).Scan(&ru, &en, &country, &region)
	if e != nil {
		t.Fatal(e)
	}
	if ru != "Владимир" || en != "Vladimir" || country != "Россия" || region != "Владимирская область" {
		t.Fatalf("names: %q %q %q %q", ru, en, country, region)
	}
	var n int
	if e = db.QueryRow(`SELECT count(*) FROM place_names_fts WHERE place_names_fts MATCH '"влади"'`).Scan(&n); e != nil || n == 0 {
		t.Fatalf("fts: %d %v", n, e)
	}
	if e = db.QueryRow(`SELECT count(*) FROM place_names WHERE name = ?`, "Историческое").Scan(&n); e != nil || n != 0 {
		t.Fatalf("historic alias indexed: %d %v", n, e)
	}
	if e = db.QueryRow(`SELECT count(*) FROM place_names WHERE name = ?`, "Альтернативное").Scan(&n); e != nil || n != 1 {
		t.Fatalf("colloquial alias missing: %d %v", n, e)
	}
	var countryEN sql.NullString
	if e = db.QueryRow(`SELECT name_en FROM countries WHERE code = ?`, "RU").Scan(&countryEN); e != nil || countryEN.Valid {
		t.Fatalf("colloquial country display: %+v %v", countryEN, e)
	}
	var raw string
	if e = db.QueryRow(`SELECT value FROM metadata WHERE key='catalog'`).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	var saved Metadata
	if e = json.Unmarshal([]byte(raw), &saved); e != nil || saved.PlaceCount != 1 {
		t.Fatalf("metadata JSON: %v %+v", e, saved)
	}
	if e = os.Remove(filepath.Join(d, "countryInfo.txt")); e != nil {
		t.Fatal(e)
	}
	if _, e = Build(context.Background(), d, out); e == nil {
		t.Fatal("expected missing file error")
	}
	if e = db.QueryRow(`SELECT count(*) FROM places`).Scan(&n); e != nil || n != 1 {
		t.Fatalf("previous snapshot: %d %v", n, e)
	}
}

func TestActiveDates(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{{"2020", "2030", true}, {"2027", "", false}, {"", "2025-12", false}, {"2026-11", "2026-11", true}, {"bad", "", false}, {"2026-02-30", "", false}} {
		if got := active(tc.from, tc.to, "2026-11-24"); got != tc.want {
			t.Errorf("active(%q,%q)=%v", tc.from, tc.to, got)
		}
	}
}
func TestBuildFailurePreservesFile(t *testing.T) {
	d := fixture(t)
	out := filepath.Join(t.TempDir(), "db.sqlite")
	old := []byte("previous index")
	if e := os.WriteFile(out, old, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(d, "cities500.zip"), []byte("invalid zip"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Build(context.Background(), d, out); e == nil {
		t.Fatal("expected invalid zip error")
	}
	got, e := os.ReadFile(out)
	if e != nil || string(got) != string(old) {
		t.Fatalf("output changed: %q %v", got, e)
	}
}

func TestBuildRejectsEmptyRequiredCatalogs(t *testing.T) {
	for _, name := range []string{"countryInfo.txt", "admin1CodesASCII.txt", "cities500.zip"} {
		t.Run(name, func(t *testing.T) {
			d := fixture(t)
			path := filepath.Join(d, name)
			if strings.HasSuffix(name, ".zip") {
				f, e := os.Create(path)
				if e != nil {
					t.Fatal(e)
				}
				z := zip.NewWriter(f)
				if _, e = z.Create("cities500.txt"); e != nil {
					t.Fatal(e)
				}
				if e = z.Close(); e != nil {
					t.Fatal(e)
				}
				if e = f.Close(); e != nil {
					t.Fatal(e)
				}
			} else if e := os.WriteFile(path, []byte("# empty\n"), 0600); e != nil {
				t.Fatal(e)
			}
			_, e := Build(context.Background(), d, filepath.Join(t.TempDir(), "index.sqlite"))
			if e == nil || !strings.Contains(e.Error(), name) {
				t.Fatalf("expected error identifying empty %s; got %v", name, e)
			}
		})
	}
}

func TestBuildPrefixProjection(t *testing.T) {
	d := fixture(t)
	path := filepath.Join(d, "cities500.zip")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, e := z.Create("cities500.txt")
	if e != nil {
		t.Fatal(e)
	}
	_, e = w.Write([]byte("1\tВладимир\tVladimir\t\t56.1\t40.4\tP\tPPLA\tRU\t\t83\t\t\t\t300000\t\t\tEurope/Moscow\t2020-01-01\n2\tВл\tVl\t\t1\t2\tP\tPPL\tRU\t\t83\t\t\t\t500000\t\t\t\t2020-01-01\n3\tВл\tVl\t\t1\t2\tP\tPPL\tBY\t\t\t\t\t\t200000\t\t\t\t2020-01-01\n"))
	if e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	out := filepath.Join(t.TempDir(), "db.sqlite")
	if _, e = Build(context.Background(), d, out); e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open("sqlite", out)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	rows, e := db.Query(`SELECT p.geoname_id,p.country_code,p.population,p.quality,n.name FROM place_short_matches p JOIN place_names n ON n.name_id=p.name_id WHERE p.query_key=? ORDER BY p.population DESC,p.quality,p.geoname_id`, "вл")
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	type record struct {
		id                  int
		country             string
		population, quality int
		name                string
	}
	var got []record
	for rows.Next() {
		var r record
		if e = rows.Scan(&r.id, &r.country, &r.population, &r.quality, &r.name); e != nil {
			t.Fatal(e)
		}
		got = append(got, r)
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	if len(got) != 3 || got[0] != (record{2, "RU", 500000, 0, "Вл"}) || got[1] != (record{1, "RU", 300000, 1, "Владимер"}) || got[2] != (record{3, "BY", 200000, 0, "Вл"}) {
		t.Fatalf("prefix rows: %+v", got)
	}
	var count int
	if e = db.QueryRow(`SELECT count(*) FROM place_short_matches WHERE query_key='vl'`).Scan(&count); e != nil || count != 3 {
		t.Fatalf("ASCII aliases: %d %v", count, e)
	}
}

func TestBuildProjectsFrequentTrigram(t *testing.T) {
	d := fixture(t)
	f, e := os.Create(filepath.Join(d, "cities500.zip"))
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, e := z.Create("cities500.txt")
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 1200; i++ {
		name := fmt.Sprintf("sand%d", i)
		if i == 1 {
			name = "san"
		}
		if i == 2 {
			name = "x-san"
		}
		if _, e = fmt.Fprintf(w, "%d\t%s\t%s\t\t1\t2\tP\tPPL\tRU\t\t83\t\t\t\t%d\t\t\t\t2020-01-01\n", i, name, name, i); e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	out := filepath.Join(t.TempDir(), "db.sqlite")
	if _, e = Build(context.Background(), d, out); e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open("sqlite", out)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var count int
	if e = db.QueryRow(`SELECT count(*) FROM place_projected_trigrams WHERE query_key='san'`).Scan(&count); e != nil || count != 1 {
		t.Fatalf("projected key: %d %v", count, e)
	}
	for _, tc := range []struct{ id, quality int }{{1, 0}, {2, 2}, {3, 1}} {
		var quality int
		if e = db.QueryRow(`SELECT quality FROM place_short_matches WHERE query_key='san' AND geoname_id=?`, tc.id).Scan(&quality); e != nil || quality != tc.quality {
			t.Errorf("place %d quality: %d %v", tc.id, quality, e)
		}
	}
	if e = db.QueryRow(`SELECT count(*) FROM place_short_matches WHERE query_key='san'`).Scan(&count); e != nil || count != 1200 {
		t.Fatalf("projected matches: %d %v", count, e)
	}
}
