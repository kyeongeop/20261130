package main

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
)

const (
	defaultSampleSize = 20
	maxSampleSize     = 100
	maxLineBytes      = 1 << 20
)

// Sample 表示一条抽样日志的脱敏前后对比。
type Sample struct {
	Line   int       `json:"line"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	Hits   []RuleHit `json:"hits"`
}

// PreviewResult 是预演接口的响应体。
type PreviewResult struct {
	LogFile       string   `json:"log_file"`
	RuleFilter    string   `json:"rule_filter,omitempty"`
	Rules         []string `json:"rules"`
	Samples       []Sample `json:"samples"`
	TotalReplaced int      `json:"total_replaced"`
	Truncated     bool     `json:"truncated"`
}

// CollectPreview 流式读取日志文件头部样本并应用脱敏规则。
// 只读取最多 sampleSize 行，不会加载整份日志。
func CollectPreview(logPath string, rules []*Rule, sampleSize int, ruleFilter string) (*PreviewResult, error) {
	if sampleSize <= 0 || sampleSize > maxSampleSize {
		sampleSize = defaultSampleSize
	}
	f, err := os.Open(logPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	res := &PreviewResult{LogFile: logPath, RuleFilter: ruleFilter}
	for _, r := range rules {
		res.Rules = append(res.Rules, r.Name)
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		before := sc.Text()
		after, hits := MaskLine(before, rules)
		if ruleFilter != "" {
			filtered := hits[:0]
			for _, h := range hits {
				if h.Rule == ruleFilter {
					filtered = append(filtered, h)
				}
			}
			hits = filtered
			if len(hits) == 0 {
				continue // 未命中筛选规则的行不展示
			}
		}
		for _, h := range hits {
			res.TotalReplaced += h.Count
		}
		res.Samples = append(res.Samples, Sample{
			Line:   lineNo,
			Before: before,
			After:  after,
			Hits:   hits,
		})
		if len(res.Samples) >= sampleSize {
			res.Truncated = true
			break
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if res.Samples == nil {
		res.Samples = []Sample{}
	}
	return res, nil
}

// PreviewHandler 提供只读脱敏预演页，访问受 token 权限控制。
type PreviewHandler struct {
	LogPath string
	Rules   []*Rule
	Token   string // 为空时拒绝一切访问
}

func (h *PreviewHandler) authorized(r *http.Request) bool {
	if h.Token == "" {
		return false
	}
	token := ""
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		token = strings.TrimPrefix(auth, "Bearer ")
	} else {
		token = r.URL.Query().Get("token")
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(h.Token)) == 1
}

func (h *PreviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "preview is read-only", http.StatusMethodNotAllowed)
		return
	}
	if !h.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="mask-preview"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	q := r.URL.Query()
	sampleSize, _ := strconv.Atoi(q.Get("n"))
	res, err := CollectPreview(h.LogPath, h.Rules, sampleSize, q.Get("rule"))
	if err != nil {
		http.Error(w, "preview failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		renderPreviewHTML(w, res)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
}
