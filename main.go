package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiGray   = "\x1b[90m"
	ansiWhite  = "\x1b[38;2;255;255;255m"
	ansiBlue   = "\x1b[38;2;87;202;255m"
	ansiGreen  = "\x1b[38;2;92;219;109m"
	ansiYellow = "\x1b[38;2;255;212;39m"
	ansiRed    = "\x1b[38;2;255;125;175m"

	barLength         = 10
	stdinTimeout      = 150 * time.Millisecond
	maxStdinBytes     = 1 << 20
	logScanBytes      = 65536
	expiredResetGrace = 60 * time.Second
	shortWindowThresh = 2 * time.Hour
	weekWindowThresh  = 24 * time.Hour
	weeklyDetectSpan  = 12 * time.Hour
)

var (
	version = "dev"

	shortTermSuffixRe = regexp.MustCompile(`(?i)-(5h|3h|hourly|shortterm)$`)
	weeklySuffixRe    = regexp.MustCompile(`(?i)-weekly$`)
	cliLogEmailRe     = regexp.MustCompile(`(?:applyAuthResult:\s*email=|authenticated successfully as\s+)([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})`)
)

type QuotaEntry struct {
	RemainingPercentage float64 `json:"remaining_percentage"`
	ResetTime           string  `json:"reset_time,omitempty"`
	Window              string  `json:"window,omitempty"`
}

type StatusCache struct {
	ShortTerm map[string]QuotaEntry `json:"shortTerm,omitempty"`
	Weekly    map[string]QuotaEntry `json:"weekly,omitempty"`
	Email     string                `json:"email,omitempty"`
	PlanTier  string                `json:"planTier,omitempty"`
	UpdatedAt int64                 `json:"updatedAt,omitempty"`
}

type accountMetaSeed struct {
	Email    string `json:"email"`
	PlanTier string `json:"planTier"`
}

type modelInfo struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Name        string `json:"name"`
}

type accountInfo struct {
	Email    string `json:"email"`
	PlanTier string `json:"plan_tier"`
}

type flexFloat struct {
	Val   float64
	Valid bool
}

// UnmarshalJSON accepts both JSON numbers and numeric strings without failing parent decode
// (兼容数字和数字字符串，并避免单个异常字段导致整体 JSON 解析失败).
func (f *flexFloat) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var n float64
	if err := json.Unmarshal(trimmed, &n); err == nil {
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			f.Val = n
			f.Valid = true
		}
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			f.Val = parsed
			f.Valid = true
		}
	}
	return nil
}

type rawQuotaBucket struct {
	RemainingFraction      *flexFloat `json:"remaining_fraction"`
	RemainingFractionCamel *flexFloat `json:"remainingFraction"`
	ResetTime              string     `json:"reset_time"`
	ResetTimeCamel         string     `json:"resetTime"`
	ResetInSeconds         *flexFloat `json:"reset_in_seconds"`
	ResetInSecondsCamel    *flexFloat `json:"resetInSeconds"`
	Window                 string     `json:"window"`
	WindowVal              string     `json:"windowVal"`
}

type inputMeta struct {
	Model    modelInfo
	Email    string
	PlanTier string
	Account  accountInfo
	Quota    map[string]*rawQuotaBucket
}

type rawInputMeta struct {
	Model    json.RawMessage `json:"model"`
	Email    json.RawMessage `json:"email"`
	PlanTier json.RawMessage `json:"plan_tier"`
	Account  json.RawMessage `json:"account"`
	Quota    json.RawMessage `json:"quota"`
}

func handleVersionFlag(args []string, out io.Writer) bool {
	if len(args) > 0 && (args[0] == "-v" || args[0] == "--version") {
		_, _ = fmt.Fprintln(out, version)
		return true
	}
	return false
}

func printUsage(out io.Writer) {
	_, _ = io.WriteString(out, `agy-statusline - ultra-lightweight statusline for Antigravity CLI (agy)

Usage:
  agy-statusline              Render 3-line ANSI statusline from stdin JSON
  agy-statusline install      Configure ~/.gemini/antigravity-cli/settings.json
  agy-statusline uninstall    Remove statusLine from settings.json
  agy-statusline --version    Print version (`+version+`)
  agy-statusline --help       Show this help message
`)
}

// handleCLI dispatches explicit management flags/subcommands before stdin reading
// so zero-arg statusline rendering stays zero-overhead and fail-open
// (在读取 stdin 前分发显式子命令，确保无参状态栏渲染零额外开销并保持严格 fail-open).
func handleCLI(args []string, stdout, stderr io.Writer) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	if handleVersionFlag(args, stdout) {
		return true, 0
	}
	switch args[0] {
	case "-h", "--help":
		printUsage(stdout)
		return true, 0
	case "install":
		homeDir, err := os.UserHomeDir()
		if err != nil || homeDir == "" {
			_, _ = fmt.Fprintf(stderr, "error: unable to determine home directory: %v\n", err)
			return true, 1
		}
		exePath, err := os.Executable()
		if err != nil || exePath == "" {
			_, _ = fmt.Fprintf(stderr, "error: unable to resolve executable path: %v\n", err)
			return true, 1
		}
		if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
			exePath = resolved
		}
		if err := runInstall(homeDir, exePath, runtime.GOOS, stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return true, 1
		}
		return true, 0
	case "uninstall":
		homeDir, err := os.UserHomeDir()
		if err != nil || homeDir == "" {
			_, _ = fmt.Fprintf(stderr, "error: unable to determine home directory: %v\n", err)
			return true, 1
		}
		if err := runUninstall(homeDir, stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return true, 1
		}
		return true, 0
	default:
		return false, 0
	}
}

// formatStatusLineCommand formats the executable path for settings.json statusLine.command;
// on Windows, paths with spaces fall back to bare agy-statusline.exe (installed on User PATH)
// to avoid Go exec.Command("cmd", "/c", ...) escaping double quotes as \"
// (生成 statusLine.command：Windows 路径含空格时改用 PATH 上的裸文件名，避免 cmd /c 转义双引号).
func formatStatusLineCommand(exePath, goos string) string {
	trimmed := strings.TrimSpace(exePath)
	if goos == "windows" {
		if strings.ContainsAny(trimmed, " \t") {
			return "agy-statusline.exe"
		}
		return trimmed
	}
	if strings.ContainsAny(trimmed, " \t") {
		return "'" + strings.ReplaceAll(trimmed, "'", `'\''`) + "'"
	}
	return trimmed
}

func marshalJSONIndentNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func runInstall(homeDir, exePath, goos string, out io.Writer) error {
	if homeDir == "" {
		return fmt.Errorf("home directory is empty")
	}
	settingsPath := filepath.Join(homeDir, ".gemini", "antigravity-cli", "settings.json")
	root := make(map[string]json.RawMessage)
	var origBytes []byte
	existed := false

	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read %s: %w", settingsPath, err)
		}
	} else {
		existed = true
		origBytes = raw
		cleaned := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
		if err := json.Unmarshal(cleaned, &root); err != nil || root == nil {
			if err == nil {
				err = fmt.Errorf("top-level JSON value must be an object")
			}
			return fmt.Errorf("invalid JSON in %s (file left untouched): %w", settingsPath, err)
		}
	}

	// Preserve any extra keys already inside statusLine (e.g. padding, stack_with_default)
	// (保留现有 statusLine 内的其他自定义字段，仅更新 type/command/enabled).
	statusLineMap := make(map[string]json.RawMessage)
	if existingSL, ok := root["statusLine"]; ok {
		var parsedSL map[string]json.RawMessage
		if err := json.Unmarshal(existingSL, &parsedSL); err == nil && parsedSL != nil {
			statusLineMap = parsedSL
		}
	}

	cmd := formatStatusLineCommand(exePath, goos)
	typeRaw, err := json.Marshal("command")
	if err != nil {
		return err
	}
	cmdRaw, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	enabledRaw, err := json.Marshal(true)
	if err != nil {
		return err
	}

	statusLineMap["type"] = typeRaw
	statusLineMap["command"] = cmdRaw
	statusLineMap["enabled"] = enabledRaw

	slRaw, err := json.Marshal(statusLineMap)
	if err != nil {
		return err
	}
	root["statusLine"] = slRaw

	newBytes, err := marshalJSONIndentNoEscape(root)
	if err != nil {
		return fmt.Errorf("encode %s: %w", settingsPath, err)
	}

	// Back up existing settings.json before modifying so users can always restore manually
	// (修改前先备份旧配置，便于用户随时手工恢复).
	if existed && !bytes.Equal(origBytes, newBytes) {
		_ = writeFileAtomic(settingsPath+".bak", origBytes, 0o644)
	}

	if err := writeFileAtomic(settingsPath, newBytes, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", settingsPath, err)
	}

	_, _ = fmt.Fprintf(out, "Installed agy-statusline in %s\n", settingsPath)
	_, _ = fmt.Fprintf(out, "  statusLine.command: %s\n", cmd)
	if isLegacyStatuslinePluginActive(homeDir) {
		_, _ = io.WriteString(out, "Tip: Detected antigravity-cli-statusline plugin. Run \"agy plugin disable antigravity-cli-statusline\" to stop Node.js hooks.\n")
	}
	_, _ = io.WriteString(out, "Restart agy (or toggle /statusline disable then /statusline enable) to apply.\n")
	return nil
}

func runUninstall(homeDir string, out io.Writer) error {
	if homeDir == "" {
		return fmt.Errorf("home directory is empty")
	}
	settingsPath := filepath.Join(homeDir, ".gemini", "antigravity-cli", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			_, _ = fmt.Fprintf(out, "Nothing to uninstall: %s not found.\n", settingsPath)
			return nil
		}
		return fmt.Errorf("read %s: %w", settingsPath, err)
	}

	cleaned := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
	var root map[string]json.RawMessage
	if err := json.Unmarshal(cleaned, &root); err != nil || root == nil {
		if err == nil {
			err = fmt.Errorf("top-level JSON value must be an object")
		}
		return fmt.Errorf("invalid JSON in %s (file left untouched): %w", settingsPath, err)
	}

	if _, exists := root["statusLine"]; !exists {
		_, _ = fmt.Fprintf(out, "Nothing to uninstall: statusLine is not configured in %s.\n", settingsPath)
		return nil
	}

	delete(root, "statusLine")
	newBytes, err := marshalJSONIndentNoEscape(root)
	if err != nil {
		return fmt.Errorf("encode %s: %w", settingsPath, err)
	}
	if err := writeFileAtomic(settingsPath, newBytes, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", settingsPath, err)
	}

	_, _ = fmt.Fprintf(out, "Removed statusLine from %s\n", settingsPath)
	return nil
}

func isLegacyStatuslinePluginActive(homeDir string) bool {
	if homeDir == "" {
		return false
	}
	pluginDir := filepath.Join(homeDir, ".gemini", "config", "plugins", "antigravity-cli-statusline")
	if _, err := os.Stat(pluginDir); err != nil {
		return false
	}
	configPath := filepath.Join(homeDir, ".gemini", "config", "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return true
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var cfg struct {
		Plugins map[string]struct {
			Enabled  *bool `json:"enabled"`
			Disabled *bool `json:"disabled"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return true
	}
	entry, ok := cfg.Plugins["antigravity-cli-statusline"]
	if !ok {
		return true
	}
	if entry.Enabled != nil && !*entry.Enabled {
		return false
	}
	if entry.Disabled != nil && *entry.Disabled {
		return false
	}
	return true
}

func main() {
	if handled, code := handleCLI(os.Args[1:], os.Stdout, os.Stderr); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}

	wroteOutput := false
	// Fail-open guard so an unexpected panic still prints 3 clean lines and exits 0
	// (兜底防 panic，确保异常时仍向 stdout 输出 3 行干净状态并以 0 退出).
	defer func() {
		if recover() != nil && !wroteOutput {
			_, _ = io.WriteString(os.Stdout, renderLines("Unknown", "Unknown", 100, "N/A", 100, "N/A"))
		}
	}()

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}

	isTTY := false
	if fi, statErr := os.Stdin.Stat(); statErr == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
		isTTY = true
	}

	out := run(os.Stdin, isTTY, homeDir, time.Now())
	_, _ = io.WriteString(os.Stdout, out)
	wroteOutput = true
}

func run(stdin io.Reader, isTTY bool, homeDir string, now time.Time) string {
	rawStdin := readStdinWithTimeout(stdin, isTTY, stdinTimeout)
	meta := parseInputMeta(rawStdin)

	cachePath := ""
	if homeDir != "" {
		cachePath = filepath.Join(homeDir, ".gemini", "tmp", "agy_statusline_cache.json")
	}

	persistedCache, cacheLoaded := loadCacheFile(cachePath)
	workingCache := cloneCache(persistedCache)
	if !cacheLoaded && homeDir != "" {
		seedCache(&workingCache, homeDir)
	}

	if incomingEmail := firstNonEmpty(meta.Email, meta.Account.Email); incomingEmail != "" {
		workingCache.Email = incomingEmail
	}
	if incomingTier := firstNonEmpty(meta.PlanTier, meta.Account.PlanTier); incomingTier != "" {
		workingCache.PlanTier = incomingTier
	}

	if parsedShort, parsedWeekly := parseMetaQuota(meta.Quota, now); len(parsedShort) > 0 || len(parsedWeekly) > 0 {
		if len(parsedShort) > 0 {
			workingCache.ShortTerm = mergeQuotaBuckets(workingCache.ShortTerm, parsedShort, false, now)
		}
		if len(parsedWeekly) > 0 {
			workingCache.Weekly = mergeQuotaBuckets(workingCache.Weekly, parsedWeekly, true, now)
		}
	}

	if workingCache.Email == "" && homeDir != "" {
		if logEmail := readEmailFromCLILogs(homeDir); logEmail != "" {
			workingCache.Email = logEmail
		}
	}

	if cachePath != "" && cacheChanged(persistedCache, workingCache) {
		workingCache.UpdatedAt = now.UnixMilli()
		writeCacheAtomic(cachePath, workingCache)
	}

	candidates := collectModelCandidateKeys(meta.Model)
	pool := resolveQuotaPool(candidates)

	shortEntry := resolveQuotaBucket(workingCache.ShortTerm, candidates, pool, now)
	weeklyEntry := resolveQuotaBucket(workingCache.Weekly, candidates, pool, now)

	shortPct, shortCountdown := normalizeResolvedEntry(shortEntry, now)
	weeklyPct, weeklyCountdown := normalizeResolvedEntry(weeklyEntry, now)

	email := workingCache.Email
	if email == "" {
		email = "Unknown"
	}
	planTier := workingCache.PlanTier
	if planTier == "" {
		planTier = "Unknown"
	}

	return renderLines(email, planTier, shortPct, shortCountdown, weeklyPct, weeklyCountdown)
}

func readStdinWithTimeout(r io.Reader, isTTY bool, timeout time.Duration) []byte {
	if isTTY || r == nil {
		return nil
	}
	ch := make(chan []byte, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(r, maxStdinBytes))
		if err != nil {
			ch <- nil
			return
		}
		ch <- data
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case data := <-ch:
		return data
	case <-timer.C:
		return nil
	}
}

// parseInputMeta decodes top-level fields independently so one malformed field never drops sibling data
// (按顶层字段分别解码，避免单个脏字段导致其余有效字段丢失).
func parseInputMeta(raw []byte) inputMeta {
	var out inputMeta
	cleaned := bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	cleaned = bytes.TrimSpace(cleaned)
	if len(cleaned) == 0 {
		return out
	}

	var rawMeta rawInputMeta
	if err := json.Unmarshal(cleaned, &rawMeta); err != nil {
		return out
	}

	if len(rawMeta.Model) > 0 {
		var s string
		if err := json.Unmarshal(rawMeta.Model, &s); err == nil {
			out.Model.DisplayName = strings.TrimSpace(s)
		} else {
			_ = json.Unmarshal(rawMeta.Model, &out.Model)
		}
	}
	if len(rawMeta.Email) > 0 {
		_ = json.Unmarshal(rawMeta.Email, &out.Email)
	}
	if len(rawMeta.PlanTier) > 0 {
		_ = json.Unmarshal(rawMeta.PlanTier, &out.PlanTier)
	}
	if len(rawMeta.Account) > 0 {
		_ = json.Unmarshal(rawMeta.Account, &out.Account)
	}
	if len(rawMeta.Quota) > 0 {
		_ = json.Unmarshal(rawMeta.Quota, &out.Quota)
	}

	return out
}

func parseMetaQuota(raw map[string]*rawQuotaBucket, now time.Time) (map[string]QuotaEntry, map[string]QuotaEntry) {
	if len(raw) == 0 {
		return nil, nil
	}

	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	shortTerm := make(map[string]QuotaEntry)
	weekly := make(map[string]QuotaEntry)

	for _, key := range keys {
		bucket := raw[key]
		if bucket == nil {
			continue
		}

		rawResetTime := firstNonEmpty(bucket.ResetTime, bucket.ResetTimeCamel)
		resetSec, hasResetSec := firstValidFloat(bucket.ResetInSeconds, bucket.ResetInSecondsCamel)

		var pct float64
		if frac, hasFrac := firstValidFloat(bucket.RemainingFraction, bucket.RemainingFractionCamel); hasFrac {
			if frac > 1 {
				pct = frac
			} else {
				pct = frac * 100
			}
			pct = clampPct(pct)
		} else if rawResetTime != "" || hasResetSec {
			pct = 0
		} else {
			pct = 100
		}

		resetTime := rawResetTime
		if resetTime == "" && hasResetSec {
			delta := time.Duration(math.Round(resetSec * float64(time.Second)))
			resetTime = now.UTC().Add(delta).Format(time.RFC3339)
		}

		entry := QuotaEntry{
			RemainingPercentage: pct,
			ResetTime:           resetTime,
		}

		lowerKey := strings.ToLower(key)
		windowStr := strings.ToLower(strings.TrimSpace(firstNonEmpty(bucket.Window, bucket.WindowVal)))
		isShortTermSuffix := shortTermSuffixRe.MatchString(key)
		isWeekly := weeklySuffixRe.MatchString(key) ||
			windowStr == "weekly" ||
			((strings.Contains(lowerKey, "argon") || strings.HasSuffix(lowerKey, "-wtu")) && !isShortTermSuffix)

		if isWeekly {
			pool := weeklySuffixRe.ReplaceAllString(key, "")
			entry.Window = "weekly"
			weekly[pool] = entry
		} else {
			pool := shortTermSuffixRe.ReplaceAllString(key, "")
			shortTerm[pool] = entry
		}
	}

	return shortTerm, weekly
}

func mergeQuotaBuckets(base, incoming map[string]QuotaEntry, defaultWeekly bool, now time.Time) map[string]QuotaEntry {
	merged := make(map[string]QuotaEntry, len(base)+len(incoming))
	for k, v := range base {
		merged[k] = v
	}

	for pool, inc := range incoming {
		existing, exists := merged[pool]
		existReset, existValid := parseResetTime(existing.ResetTime)
		incReset, incValid := parseResetTime(inc.ResetTime)

		lowerPool := strings.ToLower(pool)
		isWeekly := defaultWeekly ||
			strings.Contains(lowerPool, "weekly") ||
			strings.Contains(lowerPool, "argon") ||
			strings.HasSuffix(lowerPool, "-wtu") ||
			strings.EqualFold(existing.Window, "weekly") ||
			strings.EqualFold(inc.Window, "weekly") ||
			(existValid && existReset.Sub(now) > weeklyDetectSpan) ||
			(incValid && incReset.Sub(now) > weeklyDetectSpan)

		withWindow := func(e QuotaEntry) QuotaEntry {
			if isWeekly {
				e.Window = "weekly"
			}
			return e
		}

		if !exists {
			merged[pool] = withWindow(inc)
			continue
		}

		// Expired cached window yields to a newer or reset-less incoming entry
		// (缓存窗口已过期时，让位给更新或无重置时间的新数据).
		if existValid && !existReset.After(now) && (!incValid || incReset.After(existReset)) {
			merged[pool] = withWindow(inc)
			continue
		}

		// Expired incoming entry never overwrites a valid future cached window
		// (已过期的传入数据不覆盖仍处未来有效期的缓存窗口).
		if incValid && !incReset.After(now) && existValid && existReset.After(now) {
			merged[pool] = withWindow(existing)
			continue
		}

		// Cross-window jump beyond threshold adopts the later reset boundary
		// (跨窗口重置时间跳变超过阈值时，采纳更晚的重置窗口).
		threshold := shortWindowThresh
		if isWeekly {
			threshold = weekWindowThresh
		}
		if existValid && incValid && absDuration(incReset.Sub(existReset)) > threshold {
			if incReset.After(existReset) {
				merged[pool] = withWindow(inc)
			} else {
				merged[pool] = withWindow(existing)
			}
			continue
		}

		// Same window prefers the lower remaining percentage to suppress quota jitter
		// (同一窗口取较低剩余百分比以抑制接口抖动).
		lower, higher := existing, inc
		if inc.RemainingPercentage < existing.RemainingPercentage {
			lower, higher = inc, existing
		}
		targetReset := lower.ResetTime
		if _, ok := parseResetTime(targetReset); !ok {
			if _, okHigher := parseResetTime(higher.ResetTime); okHigher || targetReset == "" {
				targetReset = higher.ResetTime
			}
		}
		mergedEntry := QuotaEntry{
			RemainingPercentage: lower.RemainingPercentage,
			ResetTime:           targetReset,
			Window:              firstNonEmpty(lower.Window, higher.Window),
		}
		merged[pool] = withWindow(mergedEntry)
	}

	return merged
}

func loadCacheFile(path string) (StatusCache, bool) {
	if path == "" {
		return StatusCache{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return StatusCache{}, false
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var cache StatusCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return StatusCache{}, false
	}
	return cache, true
}

func seedCache(cache *StatusCache, homeDir string) {
	realQuotaPath := filepath.Join(homeDir, ".gemini", "tmp", "real_quota_cache.json")
	if seed, ok := loadCacheFile(realQuotaPath); ok {
		if len(seed.ShortTerm) > 0 {
			cache.ShortTerm = cloneQuotaMap(seed.ShortTerm)
		}
		if len(seed.Weekly) > 0 {
			cache.Weekly = cloneQuotaMap(seed.Weekly)
		}
		if seed.Email != "" {
			cache.Email = strings.TrimSpace(seed.Email)
		}
		if seed.PlanTier != "" {
			cache.PlanTier = strings.TrimSpace(seed.PlanTier)
		}
	}

	accountMetaPath := filepath.Join(homeDir, ".gemini", "tmp", "account_meta_cache.json")
	if data, err := os.ReadFile(accountMetaPath); err == nil {
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		var meta accountMetaSeed
		if json.Unmarshal(data, &meta) == nil {
			if cache.Email == "" {
				cache.Email = strings.TrimSpace(meta.Email)
			}
			if cache.PlanTier == "" {
				cache.PlanTier = strings.TrimSpace(meta.PlanTier)
			}
		}
	}
}

func readEmailFromCLILogs(homeDir string) string {
	cliDir := filepath.Join(homeDir, ".gemini", "antigravity-cli")
	candidates := []string{filepath.Join(cliDir, "cli.log")}

	logDir := filepath.Join(cliDir, "log")
	if entries, err := os.ReadDir(logDir); err == nil {
		var logs []string
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, "cli-") && strings.HasSuffix(name, ".log") {
				logs = append(logs, name)
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(logs)))
		if len(logs) > 2 {
			logs = logs[:2]
		}
		for _, name := range logs {
			candidates = append(candidates, filepath.Join(logDir, name))
		}
	}

	buf := make([]byte, logScanBytes)
	for _, p := range candidates {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		n, readErr := f.Read(buf)
		_ = f.Close()
		if n <= 0 && readErr != nil {
			continue
		}
		if match := cliLogEmailRe.FindSubmatch(buf[:n]); len(match) >= 2 {
			return string(match[1])
		}
	}
	return ""
}

func writeCacheAtomic(path string, cache StatusCache) {
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	_ = writeFileAtomic(path, data, 0o644)
}

// writeFileAtomic writes to a temp file in the destination directory and renames atomically,
// retrying rename briefly to tolerate transient Windows multi-window file locks
// (通过同目录临时文件原子替换并做短退避重试，兼容 Windows 多窗口短暂文件锁).
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agy_statusline_*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	_ = tmp.Chmod(perm)
	if err := tmp.Close(); err != nil {
		return err
	}

	backoffs := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		if err := os.Rename(tmpPath, path); err == nil {
			cleanup = false
			return nil
		} else {
			lastErr = err
		}
		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return lastErr
}

func normalizeModelName(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			b.WriteByte(c + ('a' - 'A'))
		} else if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func collectModelCandidateKeys(m modelInfo) []string {
	raw := []string{m.DisplayName, m.ID, m.Name}
	seen := make(map[string]struct{}, len(raw))
	keys := make([]string, 0, len(raw))
	for _, item := range raw {
		norm := normalizeModelName(item)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			keys = append(keys, norm)
		}
	}
	return keys
}

func resolveQuotaPool(candidates []string) string {
	// Explicit vendor keywords take precedence over generic orchestrator/codename labels
	// (显式品牌关键词优先于编排器或内部代号，避免如 Orchestrator (Claude) 误判).
	for _, key := range candidates {
		if strings.Contains(key, "claude") ||
			strings.Contains(key, "gpt") ||
			strings.Contains(key, "chatgpt") ||
			strings.Contains(key, "openai") ||
			strings.Contains(key, "anthropic") {
			return "3p"
		}
		if strings.Contains(key, "gemini") || strings.Contains(key, "google") {
			return "gemini"
		}
	}
	for _, key := range candidates {
		if strings.Contains(key, "orchestrator") ||
			strings.Contains(key, "neon") ||
			strings.Contains(key, "hydrogen") ||
			strings.Contains(key, "argon") ||
			strings.Contains(key, "carbon") {
			return "gemini"
		}
	}
	return ""
}

func isArgonPoolName(pool string) bool {
	lower := strings.ToLower(pool)
	return strings.Contains(lower, "argon") || strings.HasSuffix(lower, "-wtu")
}

func isExpiredBeyondGrace(entry QuotaEntry, now time.Time) bool {
	resetTime, ok := parseResetTime(entry.ResetTime)
	if !ok {
		return false
	}
	return !now.Before(resetTime.Add(expiredResetGrace))
}

func resolveQuotaBucket(buckets map[string]QuotaEntry, candidates []string, pool string, now time.Time) QuotaEntry {
	if len(buckets) == 0 {
		return QuotaEntry{RemainingPercentage: 100}
	}
	if pool != "" {
		if entry, ok := buckets[pool]; ok {
			return entry
		}
	}

	nonArgon := make([]string, 0, len(buckets))
	for k := range buckets {
		if !isArgonPoolName(k) {
			nonArgon = append(nonArgon, k)
		}
	}
	sort.Strings(nonArgon)
	if len(nonArgon) == 0 {
		return QuotaEntry{RemainingPercentage: 100}
	}

	// Exact normalized pool name match against candidate model keys
	// (按标准化池名与模型候选键做精确匹配).
	for _, cand := range candidates {
		for _, p := range nonArgon {
			if normalizeModelName(p) == cand {
				return buckets[p]
			}
		}
	}

	// Substring pool name match excluding the short generic "3p" alias
	// (子串匹配池名，排除过短的通用 3p 别名以防误命中).
	if len(candidates) > 0 {
		normModel := candidates[0]
		for _, p := range nonArgon {
			normPool := normalizeModelName(p)
			if len(normPool) >= 2 && normPool != "3p" && (strings.Contains(normModel, normPool) || strings.Contains(normPool, normModel)) {
				return buckets[p]
			}
		}
	}

	// Fallback to lowest remaining non-argon pool, preferring non-expired pools first
	// (兜底取剩余量最低的非 Argon 池，并优先选择未过重置宽限期的有效池).
	bestValidSet := false
	var bestValid QuotaEntry
	bestAllSet := false
	var bestAll QuotaEntry
	for _, p := range nonArgon {
		entry := buckets[p]
		if !bestAllSet || entry.RemainingPercentage < bestAll.RemainingPercentage {
			bestAll = entry
			bestAllSet = true
		}
		if !isExpiredBeyondGrace(entry, now) {
			if !bestValidSet || entry.RemainingPercentage < bestValid.RemainingPercentage {
				bestValid = entry
				bestValidSet = true
			}
		}
	}
	if bestValidSet {
		return bestValid
	}
	return bestAll
}

func normalizeResolvedEntry(entry QuotaEntry, now time.Time) (float64, string) {
	pct := clampPct(entry.RemainingPercentage)
	resetTime, ok := parseResetTime(entry.ResetTime)
	if !ok {
		return pct, "N/A"
	}
	if !now.Before(resetTime.Add(expiredResetGrace)) {
		return 100, "N/A"
	}
	diffSec := int64(math.Floor(float64(resetTime.UnixMilli()-now.UnixMilli()) / 1000.0))
	return pct, formatSecondsToCountdown(diffSec)
}

func colorByPercentage(pct float64) string {
	switch {
	case pct >= 75:
		return ansiBlue
	case pct >= 50:
		return ansiGreen
	case pct >= 25:
		return ansiYellow
	default:
		return ansiRed
	}
}

func renderBarGraph(pct float64, color string) string {
	clamped := clampPct(pct)
	filled := int(math.Floor((clamped / 100.0) * float64(barLength)))
	if clamped >= 100 {
		filled = barLength
	}
	if clamped <= 0 {
		filled = 0
	}
	empty := barLength - filled
	return "[" + color + strings.Repeat("█", filled) + ansiReset + strings.Repeat("░", empty) + "]"
}

func formatSecondsToCountdown(totalSec int64) string {
	if totalSec <= 0 {
		return "now"
	}
	minutes := (totalSec + 59) / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	mins := minutes % 60
	if hours >= 24 {
		days := hours / 24
		remH := hours % 24
		if remH > 0 {
			return fmt.Sprintf("%dd %dh", days, remH)
		}
		return fmt.Sprintf("%dd", days)
	}
	if mins > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dh", hours)
}

func renderLines(email, planTier string, shortPct float64, shortCountdown string, weeklyPct float64, weeklyCountdown string) string {
	qColor := colorByPercentage(shortPct)
	qPct := fmt.Sprintf("%d%%", int(math.Round(clampPct(shortPct))))
	qBar := renderBarGraph(shortPct, qColor)

	wColor := colorByPercentage(weeklyPct)
	wPct := fmt.Sprintf("%d%%", int(math.Round(clampPct(weeklyPct))))
	wBar := renderBarGraph(weeklyPct, wColor)

	line1 := ansiWhite + "📧 " + ansiBold + email + ansiReset + " " + ansiGray + "│" + ansiReset + " " + ansiWhite + "💎 " + ansiBold + planTier + ansiReset
	line2 := ansiWhite + "5-hr Available:" + ansiReset + " " + qColor + ansiBold + qPct + ansiReset + " " + qBar + " " + ansiGray + "│" + ansiReset + " " + ansiWhite + "5-hr Reset:" + ansiReset + " " + ansiBlue + ansiBold + shortCountdown + ansiReset
	line3 := ansiWhite + "7-day Available:" + ansiReset + " " + wColor + ansiBold + wPct + ansiReset + " " + wBar + " " + ansiGray + "│" + ansiReset + " " + ansiWhite + "7-day Reset:" + ansiReset + " " + ansiBlue + ansiBold + weeklyCountdown + ansiReset

	return line1 + "\n" + line2 + "\n" + line3 + "\n"
}

func parseResetTime(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil || t.Unix() <= 0 {
		return time.Time{}, false
	}
	return t, true
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstValidFloat(values ...*flexFloat) (float64, bool) {
	for _, v := range values {
		if v != nil && v.Valid {
			return v.Val, true
		}
	}
	return 0, false
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func cloneQuotaMap(src map[string]QuotaEntry) map[string]QuotaEntry {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]QuotaEntry, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func cloneCache(c StatusCache) StatusCache {
	return StatusCache{
		ShortTerm: cloneQuotaMap(c.ShortTerm),
		Weekly:    cloneQuotaMap(c.Weekly),
		Email:     c.Email,
		PlanTier:  c.PlanTier,
		UpdatedAt: c.UpdatedAt,
	}
}

func cacheChanged(oldCache, newCache StatusCache) bool {
	if oldCache.Email != newCache.Email || oldCache.PlanTier != newCache.PlanTier {
		return true
	}
	if !quotaMapsEqual(oldCache.ShortTerm, newCache.ShortTerm) {
		return true
	}
	if !quotaMapsEqual(oldCache.Weekly, newCache.Weekly) {
		return true
	}
	return false
}

func quotaMapsEqual(a, b map[string]QuotaEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if va.RemainingPercentage != vb.RemainingPercentage || va.ResetTime != vb.ResetTime || va.Window != vb.Window {
			return false
		}
	}
	return true
}
