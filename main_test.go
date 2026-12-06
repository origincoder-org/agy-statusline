package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveQuotaPool(t *testing.T) {
	cases := []struct {
		name  string
		model modelInfo
		want  string
	}{
		{
			name:  "gemini display name",
			model: modelInfo{DisplayName: "Gemini 4 Neon (XHigh)"},
			want:  "gemini",
		},
		{
			name:  "google id fallback",
			model: modelInfo{ID: "google-pro-2.5"},
			want:  "gemini",
		},
		{
			name:  "orchestrator neon",
			model: modelInfo{DisplayName: "Orchestrator (Neon)"},
			want:  "gemini",
		},
		{
			name:  "orchestrator carbon",
			model: modelInfo{DisplayName: "Orchestrator (Carbon)"},
			want:  "gemini",
		},
		{
			name:  "hydrogen codename",
			model: modelInfo{Name: "Hydrogen-High"},
			want:  "gemini",
		},
		{
			name:  "claude opus",
			model: modelInfo{DisplayName: "Claude Opus 5.5 (High)"},
			want:  "3p",
		},
		{
			name:  "orchestrator with claude prioritizes explicit brand",
			model: modelInfo{DisplayName: "Orchestrator (Claude Sonnet 5.5)"},
			want:  "3p",
		},
		{
			name:  "gpt model",
			model: modelInfo{ID: "gpt-5.2-codex"},
			want:  "3p",
		},
		{
			name:  "chatgpt model",
			model: modelInfo{DisplayName: "ChatGPT-4o"},
			want:  "3p",
		},
		{
			name:  "openai model",
			model: modelInfo{ID: "openai/o3"},
			want:  "3p",
		},
		{
			name:  "anthropic model",
			model: modelInfo{Name: "Anthropic Experimental"},
			want:  "3p",
		},
		{
			name:  "unknown model returns empty",
			model: modelInfo{DisplayName: "Custom Local LLM"},
			want:  "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidates := collectModelCandidateKeys(tc.model)
			got := resolveQuotaPool(candidates)
			if got != tc.want {
				t.Fatalf("resolveQuotaPool(%v) = %q, want %q", candidates, got, tc.want)
			}
		})
	}
}

func TestResolveQuotaBucketFallback(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 23, 0, 0, time.UTC)
	future := now.Add(3 * time.Hour).Format(time.RFC3339)
	expired := now.Add(-10 * time.Minute).Format(time.RFC3339)

	buckets := map[string]QuotaEntry{
		"gemini":    {RemainingPercentage: 86, ResetTime: future},
		"3p":        {RemainingPercentage: 40, ResetTime: future},
		"argon-wtu": {RemainingPercentage: 5, ResetTime: future},
		"custom":    {RemainingPercentage: 72, ResetTime: future},
	}

	cases := []struct {
		name      string
		buckets   map[string]QuotaEntry
		model     modelInfo
		wantPct   float64
		wantReset string
	}{
		{
			name:      "exact gemini pool",
			buckets:   buckets,
			model:     modelInfo{DisplayName: "Gemini 4 Neon (XHigh)"},
			wantPct:   86,
			wantReset: future,
		},
		{
			name:      "exact 3p pool",
			buckets:   buckets,
			model:     modelInfo{DisplayName: "Claude Opus 5.5"},
			wantPct:   40,
			wantReset: future,
		},
		{
			name:      "matching non-argon pool name",
			buckets:   buckets,
			model:     modelInfo{DisplayName: "Custom Pro"},
			wantPct:   72,
			wantReset: future,
		},
		{
			name:      "unknown model falls back to lowest non-argon pool",
			buckets:   buckets,
			model:     modelInfo{DisplayName: "Mystery Model"},
			wantPct:   40,
			wantReset: future,
		},
		{
			name: "fallback prefers non-expired non-argon pool over expired lower pool",
			buckets: map[string]QuotaEntry{
				"stale":  {RemainingPercentage: 10, ResetTime: expired},
				"active": {RemainingPercentage: 65, ResetTime: future},
			},
			model:     modelInfo{DisplayName: "Mystery Model"},
			wantPct:   65,
			wantReset: future,
		},
		{
			name: "only argon pools falls back to default 100",
			buckets: map[string]QuotaEntry{
				"argon":     {RemainingPercentage: 15, ResetTime: future},
				"model-wtu": {RemainingPercentage: 25, ResetTime: future},
			},
			model:     modelInfo{DisplayName: "Mystery Model"},
			wantPct:   100,
			wantReset: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidates := collectModelCandidateKeys(tc.model)
			pool := resolveQuotaPool(candidates)
			got := resolveQuotaBucket(tc.buckets, candidates, pool, now)
			if got.RemainingPercentage != tc.wantPct || got.ResetTime != tc.wantReset {
				t.Fatalf("resolveQuotaBucket() = %+v, want pct=%v reset=%q", got, tc.wantPct, tc.wantReset)
			}
		})
	}
}

func TestParseMetaQuota(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	cases := []struct {
		name       string
		jsonInput  string
		wantShort  map[string]QuotaEntry
		wantWeekly map[string]QuotaEntry
	}{
		{
			name: "zero fraction distinguished from omitted",
			jsonInput: `{
				"quota": {
					"gemini-5h": {"remaining_fraction": 0, "reset_time": "2026-12-06T12:00:00Z"},
					"3p": {"reset_time": "2026-12-06T13:00:00Z"},
					"fresh": {}
				}
			}`,
			wantShort: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 0, ResetTime: "2026-12-06T12:00:00Z"},
				"3p":     {RemainingPercentage: 0, ResetTime: "2026-12-06T13:00:00Z"},
				"fresh":  {RemainingPercentage: 100},
			},
			wantWeekly: map[string]QuotaEntry{},
		},
		{
			name: "camelCase remainingFraction percentage >1 and reset_in_seconds",
			jsonInput: `{
				"quota": {
					"gemini-hourly": {"remainingFraction": 82.5, "reset_in_seconds": 3600},
					"3p-shortterm": {"remainingFraction": 0.45, "resetInSeconds": 1800}
				}
			}`,
			wantShort: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 82.5, ResetTime: "2026-12-06T09:00:00Z"},
				"3p":     {RemainingPercentage: 45, ResetTime: "2026-12-06T08:30:00Z"},
			},
			wantWeekly: map[string]QuotaEntry{},
		},
		{
			name: "weekly suffix, window weekly, argon weekly vs argon shortterm",
			jsonInput: `{
				"quota": {
					"gemini-weekly": {"remaining_fraction": 0.85, "reset_time": "2026-12-13T02:24:33Z"},
					"3p": {"remaining_fraction": 0.6, "window": "weekly", "resetTime": "2026-12-13T00:00:00Z"},
					"argon-pool": {"remaining_fraction": 0.5, "reset_time": "2026-12-12T00:00:00Z"},
					"argon-5h": {"remaining_fraction": 0.7, "reset_time": "2026-12-06T12:00:00Z"},
					"custom-wtu": {"remaining_fraction": 120}
				}
			}`,
			wantShort: map[string]QuotaEntry{
				"argon": {RemainingPercentage: 70, ResetTime: "2026-12-06T12:00:00Z"},
			},
			wantWeekly: map[string]QuotaEntry{
				"gemini":     {RemainingPercentage: 85, ResetTime: "2026-12-13T02:24:33Z", Window: "weekly"},
				"3p":         {RemainingPercentage: 60, ResetTime: "2026-12-13T00:00:00Z", Window: "weekly"},
				"argon-pool": {RemainingPercentage: 50, ResetTime: "2026-12-12T00:00:00Z", Window: "weekly"},
				"custom-wtu": {RemainingPercentage: 100, Window: "weekly"},
			},
		},
		{
			name: "clamping negative and >100",
			jsonInput: `{
				"quota": {
					"low": {"remaining_fraction": -0.2},
					"high": {"remaining_fraction": 150}
				}
			}`,
			wantShort: map[string]QuotaEntry{
				"low":  {RemainingPercentage: 0},
				"high": {RemainingPercentage: 100},
			},
			wantWeekly: map[string]QuotaEntry{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := parseInputMeta([]byte(tc.jsonInput))
			gotShort, gotWeekly := parseMetaQuota(meta.Quota, now)
			if !quotaMapsEqual(gotShort, tc.wantShort) {
				t.Fatalf("shortTerm = %+v, want %+v", gotShort, tc.wantShort)
			}
			if !quotaMapsEqual(gotWeekly, tc.wantWeekly) {
				t.Fatalf("weekly = %+v, want %+v", gotWeekly, tc.wantWeekly)
			}
		})
	}
}

func TestMergeQuotaBuckets(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	cases := []struct {
		name          string
		base          map[string]QuotaEntry
		incoming      map[string]QuotaEntry
		defaultWeekly bool
		want          map[string]QuotaEntry
	}{
		{
			name: "expired existing yields to newer incoming",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 20, ResetTime: now.Add(-10 * time.Minute).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 95, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 95, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "expired existing yields to reset-less incoming",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 15, ResetTime: now.Add(-5 * time.Minute).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 100},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 100},
			},
		},
		{
			name: "expired incoming yields to valid future existing",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 80, ResetTime: now.Add(3 * time.Hour).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 10, ResetTime: now.Add(-2 * time.Minute).Format(time.RFC3339)},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 80, ResetTime: now.Add(3 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "shortTerm cross-window >2h picks later reset_time",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 30, ResetTime: now.Add(1 * time.Hour).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 98, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 98, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "weekly cross-window <=24h stays in same window and takes lower pct",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 70, ResetTime: now.Add(5 * 24 * time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 85, ResetTime: now.Add(5*24*time.Hour + 12*time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
			defaultWeekly: true,
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 70, ResetTime: now.Add(5 * 24 * time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
		},
		{
			name: "weekly cross-window >24h picks later reset_time",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 12, ResetTime: now.Add(2 * 24 * time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 99, ResetTime: now.Add(6 * 24 * time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
			defaultWeekly: true,
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 99, ResetTime: now.Add(6 * 24 * time.Hour).Format(time.RFC3339), Window: "weekly"},
			},
		},
		{
			name: "same window anti-jitter keeps lower pct and falls back reset_time if missing",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 86, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 82},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 82, ResetTime: now.Add(4 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "same window anti-jitter keeps cached lower pct when incoming jitters higher",
			base: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 75, ResetTime: now.Add(3 * time.Hour).Format(time.RFC3339)},
			},
			incoming: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 80, ResetTime: now.Add(3*time.Hour + 15*time.Minute).Format(time.RFC3339)},
			},
			want: map[string]QuotaEntry{
				"gemini": {RemainingPercentage: 75, ResetTime: now.Add(3 * time.Hour).Format(time.RFC3339)},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeQuotaBuckets(tc.base, tc.incoming, tc.defaultWeekly, now)
			if !quotaMapsEqual(got, tc.want) {
				t.Fatalf("mergeQuotaBuckets() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestNormalizeResolvedEntry(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	cases := []struct {
		name          string
		entry         QuotaEntry
		wantPct       float64
		wantCountdown string
	}{
		{
			name:          "future reset computes countdown",
			entry:         QuotaEntry{RemainingPercentage: 86.02, ResetTime: now.Add(4*time.Hour + 30*time.Second).Format(time.RFC3339)},
			wantPct:       86.02,
			wantCountdown: "4h 1m",
		},
		{
			name:          "within 60s grace period keeps pct with now",
			entry:         QuotaEntry{RemainingPercentage: 42, ResetTime: now.Add(-59 * time.Second).Format(time.RFC3339)},
			wantPct:       42,
			wantCountdown: "now",
		},
		{
			name:          "exactly 60s past reset resets to 100 and N/A",
			entry:         QuotaEntry{RemainingPercentage: 42, ResetTime: now.Add(-60 * time.Second).Format(time.RFC3339)},
			wantPct:       100,
			wantCountdown: "N/A",
		},
		{
			name:          "beyond 60s past reset resets to 100 and N/A",
			entry:         QuotaEntry{RemainingPercentage: 10, ResetTime: now.Add(-5 * time.Minute).Format(time.RFC3339)},
			wantPct:       100,
			wantCountdown: "N/A",
		},
		{
			name:          "epoch zero returns pct and N/A",
			entry:         QuotaEntry{RemainingPercentage: 100, ResetTime: "1970-01-01T00:00:00Z"},
			wantPct:       100,
			wantCountdown: "N/A",
		},
		{
			name:          "empty reset_time returns pct and N/A",
			entry:         QuotaEntry{RemainingPercentage: 77},
			wantPct:       77,
			wantCountdown: "N/A",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPct, gotCountdown := normalizeResolvedEntry(tc.entry, now)
			if gotPct != tc.wantPct || gotCountdown != tc.wantCountdown {
				t.Fatalf("normalizeResolvedEntry() = (%v, %q), want (%v, %q)", gotPct, gotCountdown, tc.wantPct, tc.wantCountdown)
			}
		})
	}
}

func TestBarGraphAndCountdownFormatting(t *testing.T) {
	barCases := []struct {
		name  string
		pct   float64
		want  string
		color string
	}{
		{name: "100 pct", pct: 100, color: ansiBlue, want: "[" + ansiBlue + "██████████" + ansiReset + "]"},
		{name: "86.02 pct", pct: 86.02, color: ansiBlue, want: "[" + ansiBlue + "████████" + ansiReset + "░░]"},
		{name: "75 pct blue boundary", pct: 75, color: ansiBlue, want: "[" + ansiBlue + "███████" + ansiReset + "░░░]"},
		{name: "50 pct green boundary", pct: 50, color: ansiGreen, want: "[" + ansiGreen + "█████" + ansiReset + "░░░░░]"},
		{name: "25 pct yellow boundary", pct: 25, color: ansiYellow, want: "[" + ansiYellow + "██" + ansiReset + "░░░░░░░░]"},
		{name: "9.9 pct red zero blocks", pct: 9.9, color: ansiRed, want: "[" + ansiRed + ansiReset + "░░░░░░░░░░]"},
		{name: "0 pct", pct: 0, color: ansiRed, want: "[" + ansiRed + ansiReset + "░░░░░░░░░░]"},
		{name: "negative clamped", pct: -5, color: ansiRed, want: "[" + ansiRed + ansiReset + "░░░░░░░░░░]"},
		{name: "over 100 clamped", pct: 120, color: ansiBlue, want: "[" + ansiBlue + "██████████" + ansiReset + "]"},
	}

	for _, tc := range barCases {
		t.Run("bar/"+tc.name, func(t *testing.T) {
			gotColor := colorByPercentage(tc.pct)
			if gotColor != tc.color {
				t.Fatalf("colorByPercentage(%v) = %q, want %q", tc.pct, gotColor, tc.color)
			}
			gotBar := renderBarGraph(tc.pct, gotColor)
			if gotBar != tc.want {
				t.Fatalf("renderBarGraph(%v) = %q, want %q", tc.pct, gotBar, tc.want)
			}
		})
	}

	cdCases := []struct {
		name string
		sec  int64
		want string
	}{
		{name: "negative", sec: -10, want: "now"},
		{name: "zero", sec: 0, want: "now"},
		{name: "1s rounds up to 1m", sec: 1, want: "1m"},
		{name: "60s is 1m", sec: 60, want: "1m"},
		{name: "61s is 2m", sec: 61, want: "2m"},
		{name: "59m", sec: 59 * 60, want: "59m"},
		{name: "exact 1h", sec: 3600, want: "1h"},
		{name: "4h 1m", sec: 4*3600 + 30, want: "4h 1m"},
		{name: "exact 1d", sec: 24 * 3600, want: "1d"},
		{name: "6d 18h", sec: 6*24*3600 + 18*3600 + 10, want: "6d 18h"},
	}

	for _, tc := range cdCases {
		t.Run("countdown/"+tc.name, func(t *testing.T) {
			if got := formatSecondsToCountdown(tc.sec); got != tc.want {
				t.Fatalf("formatSecondsToCountdown(%d) = %q, want %q", tc.sec, got, tc.want)
			}
		})
	}
}

func TestExactAnsiMatchOldNodeOutput(t *testing.T) {
	home := t.TempDir()
	tmpDir := filepath.Join(home, ".gemini", "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	seed := `{
		"shortTerm": {
			"gemini": {"remaining_percentage": 86.020696, "reset_time": "2026-12-06T12:24:33Z"}
		},
		"weekly": {
			"gemini": {"remaining_percentage": 84.95489, "reset_time": "2026-12-13T02:24:33Z", "window": "weekly"}
		},
		"email": "dev@example.com",
		"planTier": "Google AI Ultra"
	}`
	if err := os.WriteFile(filepath.Join(tmpDir, "real_quota_cache.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 6, 8, 24, 0, 0, time.UTC)
	stdin := strings.NewReader(`{"model":{"display_name":"Gemini 4 Neon (XHigh)"},"terminal_width":120}`)

	got := run(stdin, false, home, now)
	want := "\x1b[38;2;255;255;255m📧 \x1b[1mdev@example.com\x1b[0m \x1b[90m│\x1b[0m \x1b[38;2;255;255;255m💎 \x1b[1mGoogle AI Ultra\x1b[0m\n" +
		"\x1b[38;2;255;255;255m5-hr Available:\x1b[0m \x1b[38;2;87;202;255m\x1b[1m86%\x1b[0m [\x1b[38;2;87;202;255m████████\x1b[0m░░] \x1b[90m│\x1b[0m \x1b[38;2;255;255;255m5-hr Reset:\x1b[0m \x1b[38;2;87;202;255m\x1b[1m4h 1m\x1b[0m\n" +
		"\x1b[38;2;255;255;255m7-day Available:\x1b[0m \x1b[38;2;87;202;255m\x1b[1m85%\x1b[0m [\x1b[38;2;87;202;255m████████\x1b[0m░░] \x1b[90m│\x1b[0m \x1b[38;2;255;255;255m7-day Reset:\x1b[0m \x1b[38;2;87;202;255m\x1b[1m6d 18h\x1b[0m\n"

	if got != want {
		t.Fatalf("ANSI output mismatch:\ngot:  %q\nwant: %q", got, want)
	}

	// Verify second run with no changes does not rewrite the cache file
	// (验证数据无变化时不会重复写盘).
	cachePath := filepath.Join(tmpDir, "agy_statusline_cache.json")
	info1, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("expected seeded cache file to exist: %v", err)
	}
	time.Sleep(15 * time.Millisecond)
	_ = run(strings.NewReader(`{"model":"Gemini 4 Neon (XHigh)"}`), false, home, now.Add(time.Second))
	info2, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("stat after second run: %v", err)
	}
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatalf("cache file rewritten without changes: mtime %v -> %v", info1.ModTime(), info2.ModTime())
	}
}

func TestEmailFallbackFromCLILogs(t *testing.T) {
	home := t.TempDir()
	logDir := filepath.Join(home, ".gemini", "antigravity-cli", "log")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "cli-20261206.log"), []byte("info: authenticated successfully as fallback@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := run(strings.NewReader(`{}`), false, home, time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC))
	if !strings.Contains(got, "fallback@example.com") {
		t.Fatalf("expected email from CLI log in output, got: %q", got)
	}
}

func TestStdinTimeoutAndCorruptJSONFailOpen(t *testing.T) {
	t.Run("stdin timeout unblocks within budget", func(t *testing.T) {
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})

		start := time.Now()
		data := readStdinWithTimeout(pr, false, 40*time.Millisecond)
		elapsed := time.Since(start)
		if data != nil {
			t.Fatalf("expected nil on timeout, got %q", string(data))
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("timeout took too long: %v", elapsed)
		}
	})

	t.Run("tty skips reading", func(t *testing.T) {
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})
		if data := readStdinWithTimeout(pr, true, time.Second); data != nil {
			t.Fatalf("expected nil for TTY, got %q", string(data))
		}
	})

	t.Run("corrupt JSON and BOM fail open cleanly", func(t *testing.T) {
		home := t.TempDir()
		now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

		outCorrupt := run(strings.NewReader(`{corrupt json`), false, home, now)
		if strings.Count(outCorrupt, "\n") != 3 {
			t.Fatalf("expected 3 lines on corrupt JSON, got %q", outCorrupt)
		}
		if !strings.Contains(outCorrupt, "Unknown") || !strings.Contains(outCorrupt, "100%") || !strings.Contains(outCorrupt, "N/A") {
			t.Fatalf("unexpected fallback output: %q", outCorrupt)
		}

		bomJSON := "\xef\xbb\xbf" + `{"email":"bom@example.com","plan_tier":"Ultra"}`
		outBOM := run(strings.NewReader(bomJSON), false, home, now)
		if !strings.Contains(outBOM, "bom@example.com") || !strings.Contains(outBOM, "Ultra") {
			t.Fatalf("expected BOM-prefixed JSON to parse, got %q", outBOM)
		}
	})
}

func TestHandleVersionFlag(t *testing.T) {
	orig := version
	t.Cleanup(func() { version = orig })
	version = "v0.1.0-test"

	cases := []struct {
		name     string
		args     []string
		wantHit  bool
		wantText string
	}{
		{name: "short flag -v", args: []string{"-v"}, wantHit: true, wantText: "v0.1.0-test\n"},
		{name: "long flag --version", args: []string{"--version"}, wantHit: true, wantText: "v0.1.0-test\n"},
		{name: "empty args", args: nil, wantHit: false, wantText: ""},
		{name: "other flag ignored", args: []string{"--other"}, wantHit: false, wantText: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			gotHit := handleVersionFlag(tc.args, &buf)
			if gotHit != tc.wantHit || buf.String() != tc.wantText {
				t.Fatalf("handleVersionFlag(%v) = (%v, %q), want (%v, %q)", tc.args, gotHit, buf.String(), tc.wantHit, tc.wantText)
			}
		})
	}
}
