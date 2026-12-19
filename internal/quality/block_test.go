package quality

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The four reports of mapus man/quality/reports as of 2026-12-19, blocks only.
func TestParseAllReports(t *testing.T) {
	files, _ := filepath.Glob("testdata/reports/*.md")
	if len(files) != 4 {
		t.Fatalf("want 4 reports, got %d", len(files))
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseReport(string(data))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if b.Stand != "прод" || b.Version != "v3" || b.Days != 14 || b.Index == nil || len(b.Components) != 7 {
			t.Errorf("%s: %+v", f, b)
		}
		if name := strings.TrimSuffix(filepath.Base(f), ".md"); !strings.HasPrefix(name, b.To) {
			t.Errorf("%s: window ends %s", f, b.To)
		}
	}
}

func TestParseLatestReport(t *testing.T) {
	data, _ := os.ReadFile("testdata/reports/2026-12-18_14d.md")
	b, err := ParseReport(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if b.From != "2026-12-04" || b.To != "2026-12-18" || *b.Index != 71 || *b.CILow != 69 || *b.CIHigh != 74 {
		t.Fatalf("window and index: %+v", b)
	}
	if b.Computed != "2026-12-18" || b.MarksRules != "3" || b.Sagas != 7404 {
		t.Fatalf("head: %+v", b)
	}
	if b.Change != "+3 к 68 за [2026-11-27, 2026-12-11)" {
		t.Fatalf("change %q", b.Change)
	}
	k1, k3, k6 := b.Components[0], b.Components[2], b.Components[5]
	if k1.Code != "К1" || k1.Title != "Исход" || k1.Weight != 20 || *k1.Raw != 0.990 || k1.Counted != 7269 || *k1.Score != 0.81 {
		t.Fatalf("К1 %+v", k1)
	}
	if *k3.Raw != 91.0 || k6.Title != "Скорость (Apdex, T = 60 с)" {
		t.Fatalf("К3 %+v К6 %+v", k3, k6)
	}
}

func TestParseVariants(t *testing.T) {
	data, _ := os.ReadFile("testdata/reports/2026-12-18_14d.md")
	good := string(data)
	for _, tc := range []struct {
		name, from, to string
		ok             bool
		check          func(Block) bool
	}{
		{"no interval", "71 (90 %: 69–74)", "71", true, func(b Block) bool { return *b.Index == 71 && b.CILow == nil }},
		{"not computed", "71 (90 %: 69–74)", "не считается — мало саг", true,
			func(b Block) bool { return b.Index == nil && b.NotComputed == "мало саг" }},
		{"dash value", "| 0,990 | 7269 | 0,81 |", "| — | 7269 | — |", true,
			func(b Block) bool { return b.Components[0].Raw == nil && b.Components[0].Score == nil }},
		{"failure flag", "| 0,61 |", "| 0,61 ⚠ |", true, func(b Block) bool { return b.Components[5].Failed }},
		{"no change to compare", "Изменение: +3 к 68 за [2026-11-27, 2026-12-11).", "Изменение: сравнить не с чем.", true,
			func(b Block) bool { return b.Change == "сравнить не с чем" }},
		{"unknown marks rules", "правила признаков 3, расчёт", "правила признаков —, расчёт", true,
			func(b Block) bool { return b.MarksRules == "—" }},
		{"versions differ", "Индекс качества v3", "Индекс качества v4", false, nil},
		{"index above its interval", "71 (90 %: 69–74)", "75 (90 %: 69–74)", false, nil},
		{"weights do not sum to 100", "| Исход | 20 |", "| Исход | 25 |", false, nil},
		{"row out of order", "| К2 | Чистый итог |", "| К9 | Чистый итог |", false, nil},
		{"table head renamed", "| № | Компонент |", "| № | Показатель |", false, nil},
		{"score above 1", "| 7269 | 0,81 |", "| 7269 | 1,81 |", false, nil},
		{"hyphen instead of en dash", "69–74", "69-74", false, nil},
		{"two blocks", BlockEnd, BlockEnd + "\n" + BlockBegin + "\n" + BlockEnd, false, nil},
	} {
		text := strings.Replace(good, tc.from, tc.to, 1)
		if text == good {
			t.Fatalf("%s: replacement did not apply", tc.name)
		}
		b, err := ParseReport(text)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err %v", tc.name, err)
			continue
		}
		if tc.ok && !tc.check(b) {
			t.Errorf("%s: %+v", tc.name, b)
		}
	}
	if _, err := ParseReport("# Сводка\nбез блока"); !errors.Is(err, ErrNoBlock) {
		t.Errorf("no block: %v", err)
	}
}

func TestHistoryLastCalculationWins(t *testing.T) {
	data, _ := os.ReadFile("testdata/index.csv")
	pts, err := ParseHistory(data)
	if err != nil {
		t.Fatal(err)
	}
	// 8 rows, 5 windows; [11-13, 11-27) is computed v1, v2, v3 — v3 (70) stays.
	if len(pts) != 5 {
		t.Fatalf("%d points: %+v", len(pts), pts)
	}
	first, second := pts[0], pts[1]
	if first.From != "2026-10-16" || first.Version != "v3" || first.Index != 73 {
		t.Fatalf("first %+v", first)
	}
	if second.To != "2026-11-27" || second.Version != "v3" || second.Index != 70 || *second.CILow != 67 {
		t.Fatalf("second %+v", second)
	}
	if second.Scores[0] == nil {
		t.Fatal("scores are read")
	}
	if _, err := ParseHistory([]byte("from,to\n")); err == nil {
		t.Fatal("missing columns must fail")
	}
}

func TestSeriesReportReplacesHistory(t *testing.T) {
	data, _ := os.ReadFile("testdata/index.csv")
	hist, _ := ParseHistory(data)
	rep, _ := os.ReadFile("testdata/reports/2026-12-18_14d.md")
	b, _ := ParseReport(string(rep))
	p, ok := PointOf("2026-12-18_14d", b)
	if !ok {
		t.Fatal("point")
	}
	short := Point{From: "2026-12-11", To: "2026-12-18", Version: "v3", Index: 1}
	s := Series(hist, []Point{p, short}, 14)
	last := s[len(s)-1]
	if len(s) != 5 || last.Report != "2026-12-18_14d" || *last.Scores[0] != 0.81 {
		t.Fatalf("series %+v", s)
	}
}
