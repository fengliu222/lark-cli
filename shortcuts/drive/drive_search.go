// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"

	"github.com/larksuite/cli/internal/core"
	"github.com/larksuite/cli/internal/output"
	"github.com/larksuite/cli/shortcuts/common"
)

// ─────────────────────────────────────────────────────────────────────────────
// TEMP-PPE: remove this whole block, the two TEMP-PPE call sites in
// callDriveSearchAPI, the TEMP-PPE debug helpers below the function, AND the
// TEMP-PPE-TOKEN line inside driveSearchDumpRequest, once doc_wiki/search is
// rolled out to online. After removal, callDriveSearchAPI can be simplified
// back to `runtime.CallAPI(...)` since the only reason it uses DoAPI is to
// inject the x-tt-env header.
//
// The debug dump currently prints the real user access token so the generated
// curl can be copy-pasted directly. This is safe only while PPE testing is
// scoped to a small group — never let this reach online or an external build.
//
// To find every piece to delete:  grep -n 'TEMP-PPE' shortcuts/drive/drive_search.go
// ─────────────────────────────────────────────────────────────────────────────

// TEMP-PPE: route requests to the PPE stack where the new API is currently
// deployed. Delete when the online rollout completes.
const (
	driveSearchEnvHeaderKey   = "x-tt-env"
	driveSearchEnvHeaderValue = "ppe_oapi_with_activity_search"
)

var driveSearchSortValues = []string{
	"default",
	"edit_time",
	"edit_time_asc",
	"open_time",
	"create_time",
	"create_time_asc",
	"entity_create_time_desc",
	"entity_create_time_asc",
}

var driveSearchDocTypeSet = map[string]struct{}{
	"DOC": {}, "SHEET": {}, "BITABLE": {}, "MINDNOTE": {}, "FILE": {},
	"WIKI": {}, "DOCX": {}, "FOLDER": {}, "CATALOG": {}, "SLIDES": {}, "SHORTCUT": {},
}

// driveSearchHourAggregatedFields lists filter keys the server aggregates at
// hour granularity. We pre-snap start/end and emit a stderr notice so callers
// see what was sent and why.
var driveSearchHourAggregatedFields = map[string]struct{}{
	"my_edit_time":    {},
	"my_comment_time": {},
}

// DriveSearch searches docs/wikis via the v2 doc_wiki/search API using flat
// flags instead of a nested JSON filter, which is friendlier for AI agents and
// `--help` readers.
var DriveSearch = common.Shortcut{
	Service:     "drive",
	Command:     "+search",
	Description: "Search Lark docs, Wiki, and spreadsheet files with flat filters (Search v2: doc_wiki/search)",
	Risk:        "read",
	Scopes:      []string{"search:docs:read"},
	AuthTypes:   []string{"user"},
	HasFormat:   true,
	Flags: []common.Flag{
		{Name: "query", Desc: "search keyword (may be empty to browse by filter only)"},

		{Name: "mine", Type: "bool", Desc: "restrict to docs I created (uses current user's open_id)"},
		{Name: "creator-ids", Desc: "comma-separated creator open_ids; mutually exclusive with --mine"},

		{Name: "edited-since", Desc: "start of [my edited] time window (e.g. 7d, 1m, 1y, 2026-04-01, RFC3339, unix seconds)"},
		{Name: "edited-until", Desc: "end of [my edited] time window"},
		{Name: "commented-since", Desc: "start of [my commented] time window"},
		{Name: "commented-until", Desc: "end of [my commented] time window"},
		{Name: "opened-since", Desc: "start of [my opened] time window"},
		{Name: "opened-until", Desc: "end of [my opened] time window"},
		{Name: "created-since", Desc: "start of [document created] time window"},
		{Name: "created-until", Desc: "end of [document created] time window"},

		{Name: "doc-types", Desc: "comma-separated types: DOC,SHEET,BITABLE,MINDNOTE,FILE,WIKI,DOCX,FOLDER,CATALOG,SLIDES,SHORTCUT"},
		{Name: "folder-tokens", Desc: "comma-separated folder tokens (doc-only; mutually exclusive with --space-ids)"},
		{Name: "space-ids", Desc: "comma-separated wiki space IDs (wiki-only; mutually exclusive with --folder-tokens)"},
		{Name: "chat-ids", Desc: "comma-separated chat IDs"},
		{Name: "sharer-ids", Desc: "comma-separated sharer open_ids"},

		{Name: "only-title", Type: "bool", Desc: "match titles only"},
		{Name: "only-comment", Type: "bool", Desc: "search comments only"},
		{Name: "sort", Desc: "sort type", Enum: driveSearchSortValues},

		{Name: "page-token", Desc: "pagination token from a previous response"},
		{Name: "page-size", Default: "15", Desc: "page size (1-20, default 15)"},
	},
	Tips: []string{
		"Time flags accept relative (e.g. 7d, 1m, 1y), absolute (2026-04-01, RFC3339), or unix seconds.",
		"my_edit_time and my_comment_time are hour-aggregated server-side; sub-hour inputs are snapped and a notice is printed to stderr.",
		"Use --mine for a quick \"docs I created\" filter. For other people, use --creator-ids ou_xxx,ou_yyy.",
		"--folder-tokens limits to doc-only search; --space-ids limits to wiki-only. They cannot be combined.",
	},
	DryRun: func(ctx context.Context, runtime *common.RuntimeContext) *common.DryRunAPI {
		spec := readDriveSearchSpec(runtime)
		reqBody, notices, err := buildDriveSearchRequest(spec, runtime.UserOpenId(), time.Now())
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		for _, n := range notices {
			fmt.Fprintln(runtime.IO().ErrOut, n)
		}
		return common.NewDryRunAPI().
			POST("/open-apis/search/v2/doc_wiki/search").
			Body(reqBody).
			Set("extra_headers", map[string]string{driveSearchEnvHeaderKey: driveSearchEnvHeaderValue})
	},
	Execute: func(ctx context.Context, runtime *common.RuntimeContext) error {
		spec := readDriveSearchSpec(runtime)
		reqBody, notices, err := buildDriveSearchRequest(spec, runtime.UserOpenId(), time.Now())
		if err != nil {
			return err
		}
		for _, n := range notices {
			fmt.Fprintln(runtime.IO().ErrOut, n)
		}

		data, err := callDriveSearchAPI(runtime, reqBody)
		if err != nil {
			return err
		}
		items, _ := data["res_units"].([]interface{})
		normalizedItems := addDriveSearchIsoTimeFields(items)

		resultData := map[string]interface{}{
			"total":      data["total"],
			"has_more":   data["has_more"],
			"page_token": data["page_token"],
			"results":    normalizedItems,
		}

		runtime.OutFormat(resultData, &output.Meta{Count: len(normalizedItems)}, func(w io.Writer) {
			renderDriveSearchTable(w, data, normalizedItems)
		})
		return nil
	},
}

// driveSearchSpec is the parsed flag set for a single +search invocation.
type driveSearchSpec struct {
	Query     string
	PageToken string
	PageSize  string

	Mine       bool
	CreatorIDs []string

	EditedSince    string
	EditedUntil    string
	CommentedSince string
	CommentedUntil string
	OpenedSince    string
	OpenedUntil    string
	CreatedSince   string
	CreatedUntil   string

	DocTypes     []string
	FolderTokens []string
	SpaceIDs     []string
	ChatIDs      []string
	SharerIDs    []string

	OnlyTitle   bool
	OnlyComment bool
	Sort        string
}

func readDriveSearchSpec(runtime *common.RuntimeContext) driveSearchSpec {
	return driveSearchSpec{
		Query:     runtime.Str("query"),
		PageToken: runtime.Str("page-token"),
		PageSize:  runtime.Str("page-size"),

		Mine:       runtime.Bool("mine"),
		CreatorIDs: common.SplitCSV(runtime.Str("creator-ids")),

		EditedSince:    runtime.Str("edited-since"),
		EditedUntil:    runtime.Str("edited-until"),
		CommentedSince: runtime.Str("commented-since"),
		CommentedUntil: runtime.Str("commented-until"),
		OpenedSince:    runtime.Str("opened-since"),
		OpenedUntil:    runtime.Str("opened-until"),
		CreatedSince:   runtime.Str("created-since"),
		CreatedUntil:   runtime.Str("created-until"),

		DocTypes:     common.SplitCSV(runtime.Str("doc-types")),
		FolderTokens: common.SplitCSV(runtime.Str("folder-tokens")),
		SpaceIDs:     common.SplitCSV(runtime.Str("space-ids")),
		ChatIDs:      common.SplitCSV(runtime.Str("chat-ids")),
		SharerIDs:    common.SplitCSV(runtime.Str("sharer-ids")),

		OnlyTitle:   runtime.Bool("only-title"),
		OnlyComment: runtime.Bool("only-comment"),
		Sort:        strings.TrimSpace(runtime.Str("sort")),
	}
}

// buildDriveSearchRequest turns the parsed spec into the API request body and a
// list of stderr notices (e.g. hour-snap adjustments). It does all validation
// that depends on the combination of flag values.
func buildDriveSearchRequest(spec driveSearchSpec, userOpenID string, now time.Time) (map[string]interface{}, []string, error) {
	if spec.Mine && len(spec.CreatorIDs) > 0 {
		return nil, nil, output.ErrValidation("cannot combine --mine and --creator-ids")
	}
	if len(spec.FolderTokens) > 0 && len(spec.SpaceIDs) > 0 {
		return nil, nil, output.ErrValidation("cannot combine --folder-tokens and --space-ids; doc and wiki scoped search cannot be combined")
	}
	if spec.Mine && userOpenID == "" {
		return nil, nil, output.ErrValidation("--mine requires a logged-in user open_id, but none is configured; run `lark-cli auth login` or set user open_id in config")
	}

	if err := validateDocTypes(spec.DocTypes); err != nil {
		return nil, nil, err
	}

	pageSize, err := parseDriveSearchPageSize(spec.PageSize)
	if err != nil {
		return nil, nil, err
	}

	request := map[string]interface{}{
		"query":     spec.Query,
		"page_size": pageSize,
	}
	if spec.PageToken != "" {
		request["page_token"] = spec.PageToken
	}

	filter := map[string]interface{}{}
	var notices []string

	// Creator identity.
	switch {
	case spec.Mine:
		filter["creator_ids"] = []string{userOpenID}
	case len(spec.CreatorIDs) > 0:
		filter["creator_ids"] = spec.CreatorIDs
	}

	// Time dimensions — each fills at most one filter key; hour-aggregated ones
	// also contribute notices.
	timeDims := []struct {
		key        string
		since, til string
	}{
		{"my_edit_time", spec.EditedSince, spec.EditedUntil},
		{"my_comment_time", spec.CommentedSince, spec.CommentedUntil},
		{"open_time", spec.OpenedSince, spec.OpenedUntil},
		{"create_time", spec.CreatedSince, spec.CreatedUntil},
	}
	for _, d := range timeDims {
		rng, dimNotices, err := buildTimeRangeFilter(d.key, d.since, d.til, now)
		if err != nil {
			return nil, nil, err
		}
		if rng != nil {
			filter[d.key] = rng
		}
		notices = append(notices, dimNotices...)
	}

	// Scalar scope filters.
	if len(spec.DocTypes) > 0 {
		filter["doc_types"] = spec.DocTypes
	}
	if len(spec.ChatIDs) > 0 {
		filter["chat_ids"] = spec.ChatIDs
	}
	if len(spec.SharerIDs) > 0 {
		filter["sharer_ids"] = spec.SharerIDs
	}
	if spec.OnlyTitle {
		filter["only_title"] = true
	}
	if spec.OnlyComment {
		filter["only_comment"] = true
	}
	if spec.Sort != "" {
		filter["sort_type"] = strings.ToUpper(spec.Sort)
	}

	// Wiki-/folder-scoped variants: keep the shared filter, then add the
	// scope-specific key only into the correct side.
	switch {
	case len(spec.FolderTokens) > 0:
		docFilter := cloneDriveSearchFilter(filter)
		docFilter["folder_tokens"] = spec.FolderTokens
		request["doc_filter"] = docFilter
	case len(spec.SpaceIDs) > 0:
		wikiFilter := cloneDriveSearchFilter(filter)
		wikiFilter["space_ids"] = spec.SpaceIDs
		request["wiki_filter"] = wikiFilter
	default:
		request["doc_filter"] = cloneDriveSearchFilter(filter)
		request["wiki_filter"] = cloneDriveSearchFilter(filter)
	}

	return request, notices, nil
}

func parseDriveSearchPageSize(raw string) (int, error) {
	if raw == "" {
		return 15, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, output.ErrValidation("--page-size must be a number, got %q", raw)
	}
	if n <= 0 {
		return 15, nil
	}
	if n > 20 {
		n = 20
	}
	return n, nil
}

func validateDocTypes(values []string) error {
	for _, v := range values {
		if _, ok := driveSearchDocTypeSet[strings.ToUpper(v)]; !ok {
			return output.ErrValidation("--doc-types contains unknown value %q (allowed: DOC,SHEET,BITABLE,MINDNOTE,FILE,WIKI,DOCX,FOLDER,CATALOG,SLIDES,SHORTCUT)", v)
		}
	}
	return nil
}

// buildTimeRangeFilter parses since/until for one dimension and applies hour
// snapping for server-aggregated fields. Returns nil range when both inputs
// are empty.
func buildTimeRangeFilter(key, since, until string, now time.Time) (map[string]interface{}, []string, error) {
	if since == "" && until == "" {
		return nil, nil, nil
	}
	_, hourAggregated := driveSearchHourAggregatedFields[key]

	rng := map[string]interface{}{}
	var notices []string

	if since != "" {
		unix, err := parseTimeValue(since, now)
		if err != nil {
			return nil, nil, output.ErrValidation("invalid --%s-since %q: %s", timeDimCLIName(key), since, err)
		}
		if hourAggregated && unix%3600 != 0 {
			snapped := floorHour(unix)
			notices = append(notices, formatHourSnapNotice(key, "start", unix, snapped))
			unix = snapped
		}
		rng["start"] = unix
	}
	if until != "" {
		unix, err := parseTimeValue(until, now)
		if err != nil {
			return nil, nil, output.ErrValidation("invalid --%s-until %q: %s", timeDimCLIName(key), until, err)
		}
		if hourAggregated && unix%3600 != 0 {
			snapped := ceilHour(unix)
			notices = append(notices, formatHourSnapNotice(key, "end", unix, snapped))
			unix = snapped
		}
		rng["end"] = unix
	}
	return rng, notices, nil
}

// timeDimCLIName maps a filter key back to the CLI flag prefix, for error
// messages that say "--edited-since" rather than "my_edit_time.start".
func timeDimCLIName(key string) string {
	switch key {
	case "my_edit_time":
		return "edited"
	case "my_comment_time":
		return "commented"
	case "open_time":
		return "opened"
	case "create_time":
		return "created"
	}
	return key
}

func formatHourSnapNotice(key, side string, before, after int64) string {
	return fmt.Sprintf("notice: %s has hour-level granularity server-side; %s %s → %s",
		key, side,
		time.Unix(before, 0).Format("2006-01-02 15:04:05"),
		time.Unix(after, 0).Format("2006-01-02 15:04:05"),
	)
}

func floorHour(unix int64) int64 {
	return unix - (unix % 3600)
}

func ceilHour(unix int64) int64 {
	if unix%3600 == 0 {
		return unix
	}
	return floorHour(unix) + 3600
}

var driveSearchRelativeRe = regexp.MustCompile(`^(\d+)([dmy])$`)

// parseTimeValue accepts relative (7d, 1m=30d, 1y=365d), absolute dates in a
// few common layouts, RFC3339, and raw unix seconds.
func parseTimeValue(input string, now time.Time) (int64, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return 0, fmt.Errorf("empty value")
	}

	if m := driveSearchRelativeRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		var days int
		switch m[2] {
		case "d":
			days = n
		case "m":
			days = n * 30
		case "y":
			days = n * 365
		}
		return now.Add(-time.Duration(days) * 24 * time.Hour).Unix(), nil
	}

	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix(), nil
		}
	}

	// Digit-only string at the end so "20260423" doesn't get misread as unix.
	// Real unix seconds for recent times are 10 digits; be conservative and
	// require length >= 10 to avoid matching YYYYMMDD.
	if len(s) >= 10 {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, nil
		}
	}

	return 0, fmt.Errorf("expected relative (7d/1m/1y), date (YYYY-MM-DD[ HH:MM:SS]), RFC3339, or unix seconds")
}

// callDriveSearchAPI posts the request with the PPE routing header and parses
// the standard Lark {code, msg, data} envelope. We can't use CallAPI because it
// has no way to inject custom headers.
func callDriveSearchAPI(runtime *common.RuntimeContext, reqBody map[string]interface{}) (map[string]interface{}, error) {
	apiPath := "/open-apis/search/v2/doc_wiki/search"
	req := &larkcore.ApiReq{
		HttpMethod: http.MethodPost,
		ApiPath:    apiPath,
		Body:       reqBody,
	}
	h := make(http.Header)
	h.Set(driveSearchEnvHeaderKey, driveSearchEnvHeaderValue)

	// TEMP-PPE: debug dump (remove with the PPE header block)
	driveSearchDumpRequest(runtime, apiPath, reqBody, h)

	resp, err := runtime.DoAPI(req, larkcore.WithHeaders(h))

	// TEMP-PPE: debug dump (remove with the PPE header block)
	driveSearchDumpResponse(runtime, resp)

	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		body := strings.TrimSpace(string(resp.RawBody))
		if body == "" {
			return nil, fmt.Errorf("drive +search failed: HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("drive +search failed: HTTP %d: %s", resp.StatusCode, body)
	}

	var envelope map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(resp.RawBody))
	dec.UseNumber()
	if err := dec.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("drive +search failed: response parse error: %w", err)
	}
	return common.HandleApiResult(envelope, nil, "drive +search failed")
}

// TEMP-PPE: debug helpers (remove with the PPE header block).
// Dumps a curl-equivalent of the outgoing request and the incoming log_id to
// stderr so testers can reproduce requests or forward the log_id to the search
// backend team.

func driveSearchDumpRequest(runtime *common.RuntimeContext, apiPath string, body interface{}, headers http.Header) {
	errOut := runtime.IO().ErrOut
	bodyJSON, _ := json.Marshal(body)
	host := "https://open.feishu.cn"
	if runtime.Config != nil {
		host = core.ResolveOpenBaseURL(runtime.Config.Brand)
	}
	// TEMP-PPE-TOKEN: print real token for local reproduction; revert to placeholder before sharing.
	tokenLine := "    -H 'Authorization: Bearer <user_access_token>' \\"
	if tok, err := runtime.AccessToken(); err == nil && tok != "" {
		tokenLine = fmt.Sprintf("    -H 'Authorization: Bearer %s' \\", tok)
	}
	fmt.Fprintln(errOut, "[drive +search DEBUG] equivalent curl:")
	fmt.Fprintf(errOut, "  curl -X POST %q \\\n", host+apiPath)
	fmt.Fprintln(errOut, tokenLine)
	fmt.Fprintln(errOut, `    -H 'Content-Type: application/json' \`)
	for k, vs := range headers {
		for _, v := range vs {
			fmt.Fprintf(errOut, "    -H '%s: %s' \\\n", k, v)
		}
	}
	fmt.Fprintf(errOut, "    -d %s\n", shellQuote(string(bodyJSON)))
}

func driveSearchDumpResponse(runtime *common.RuntimeContext, resp *larkcore.ApiResp) {
	if resp == nil {
		return
	}
	logID := ""
	if resp.Header != nil {
		logID = resp.Header.Get("X-Tt-Logid")
	}
	if logID == "" && len(resp.RawBody) > 0 {
		// Error envelopes carry log_id inside "error.log_id"; parse as fallback.
		var envelope struct {
			Error struct {
				LogID string `json:"log_id"`
			} `json:"error"`
		}
		_ = json.Unmarshal(resp.RawBody, &envelope)
		logID = envelope.Error.LogID
	}
	fmt.Fprintf(runtime.IO().ErrOut, "[drive +search DEBUG] response: HTTP %d log_id=%s\n", resp.StatusCode, logID)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// TEMP-PPE: end of debug helpers block

func cloneDriveSearchFilter(src map[string]interface{}) map[string]interface{} {
	dst := make(map[string]interface{}, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// renderDriveSearchTable mirrors the column layout of doc +search so the pretty
// output is consistent for users switching between the two.
func renderDriveSearchTable(w io.Writer, data map[string]interface{}, items []interface{}) {
	if len(items) == 0 {
		fmt.Fprintln(w, "No matching results found.")
		return
	}

	htmlTagRe := regexp.MustCompile(`</?h>`)
	var rows []map[string]interface{}
	for _, item := range items {
		u, _ := item.(map[string]interface{})
		if u == nil {
			continue
		}
		rawTitle := fmt.Sprintf("%v", u["title_highlighted"])
		title := htmlTagRe.ReplaceAllString(rawTitle, "")
		title = common.TruncateStr(title, 50)

		resultMeta, _ := u["result_meta"].(map[string]interface{})
		docTypes := ""
		if resultMeta != nil {
			docTypes = fmt.Sprintf("%v", resultMeta["doc_types"])
		}
		entityType := fmt.Sprintf("%v", u["entity_type"])
		typeStr := docTypes
		if typeStr == "" || typeStr == "<nil>" {
			typeStr = entityType
		}

		url := ""
		editTime := ""
		if resultMeta != nil {
			url = fmt.Sprintf("%v", resultMeta["url"])
			editTime = fmt.Sprintf("%v", resultMeta["update_time_iso"])
		}
		if len(url) > 80 {
			url = url[:80]
		}

		rows = append(rows, map[string]interface{}{
			"type":      typeStr,
			"title":     title,
			"edit_time": editTime,
			"url":       url,
		})
	}

	output.PrintTable(w, rows)
	moreHint := ""
	hasMore, _ := data["has_more"].(bool)
	if hasMore {
		moreHint = " (more available, use --format json to get page_token, then --page-token to paginate)"
	}
	fmt.Fprintf(w, "\n%d result(s)%s\n", len(rows), moreHint)
}

// addDriveSearchIsoTimeFields recursively annotates every `*_time` numeric
// field with a matching `*_time_iso` RFC3339 string, so clients that parse
// JSON output don't have to convert epoch timestamps themselves.
func addDriveSearchIsoTimeFields(value interface{}) []interface{} {
	arr, ok := value.([]interface{})
	if !ok {
		return nil
	}
	out := make([]interface{}, len(arr))
	for i, item := range arr {
		out[i] = addDriveSearchIsoTimeFieldsOne(item)
	}
	return out
}

func addDriveSearchIsoTimeFieldsOne(value interface{}) interface{} {
	switch v := value.(type) {
	case []interface{}:
		result := make([]interface{}, len(v))
		for i, item := range v {
			result[i] = addDriveSearchIsoTimeFieldsOne(item)
		}
		return result
	case map[string]interface{}:
		out := make(map[string]interface{})
		for key, item := range v {
			if strings.HasSuffix(key, "_time_iso") {
				out[key] = item
				continue
			}
			out[key] = addDriveSearchIsoTimeFieldsOne(item)
			if strings.HasSuffix(key, "_time") {
				if iso := unixToISO8601(item); iso != "" {
					out[key+"_iso"] = iso
				}
			}
		}
		return out
	default:
		return value
	}
}

func unixToISO8601(v interface{}) string {
	if v == nil {
		return ""
	}
	var num float64
	switch val := v.(type) {
	case float64:
		num = val
	case json.Number:
		parsed, err := val.Float64()
		if err != nil {
			return ""
		}
		num = parsed
	case string:
		parsed, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return ""
		}
		num = parsed
	case int64:
		num = float64(val)
	case int:
		num = float64(val)
	default:
		return ""
	}
	if math.IsInf(num, 0) || math.IsNaN(num) {
		return ""
	}
	secs := int64(num)
	if num >= 1e12 {
		secs = secs / 1000
	}
	return time.Unix(secs, 0).Format(time.RFC3339)
}
