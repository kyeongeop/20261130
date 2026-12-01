package main

import (
	"fmt"
	"html"
	"io"
	"strings"
)

// renderPreviewHTML 渲染简单的只读预演页，供业务方在浏览器查看。
func renderPreviewHTML(w io.Writer, res *PreviewResult) {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh"><head><meta charset="utf-8">` +
		`<title>脱敏预演</title><style>body{font-family:monospace;margin:2em}` +
		`table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccc;` +
		`padding:4px 8px;text-align:left;vertical-align:top}th{background:#f0f0f0}` +
		`.hits{color:#888}</style></head><body><h1>脱敏预演（只读）</h1>`)
	fmt.Fprintf(&b, `<p>日志文件：%s　样本数：%d　替换总数：%d　截断：%v`,
		html.EscapeString(res.LogFile), len(res.Samples), res.TotalReplaced, res.Truncated)
	if res.RuleFilter != "" {
		fmt.Fprintf(&b, `　规则筛选：%s`, html.EscapeString(res.RuleFilter))
	}
	b.WriteString(`</p><form method="get"><label>按规则筛选：<select name="rule"><option value="">（全部）</option>`)
	for _, name := range res.Rules {
		sel := ""
		if name == res.RuleFilter {
			sel = ` selected`
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, html.EscapeString(name), sel, html.EscapeString(name))
	}
	b.WriteString(`</select></label> <button type="submit">筛选</button></form>`)
	b.WriteString(`<table><tr><th>行号</th><th>脱敏前</th><th>脱敏后</th><th>命中规则（次数）</th></tr>`)
	for _, s := range res.Samples {
		var hits []string
		for _, h := range s.Hits {
			hits = append(hits, fmt.Sprintf("%s(%d)", html.EscapeString(h.Rule), h.Count))
		}
		fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td>%s</td><td class="hits">%s</td></tr>`,
			s.Line, html.EscapeString(s.Before), html.EscapeString(s.After), strings.Join(hits, ", "))
	}
	b.WriteString(`</table></body></html>`)
	_, _ = io.WriteString(w, b.String())
}
