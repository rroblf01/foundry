package debugtoolbar

import (
	"bytes"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// shortSQL hides a long column list, which the title of the cell keeps.
func shortSQL(sql string) string {
	if rest, ok := strings.CutPrefix(sql, "SELECT "); ok {
		if columns, from, ok := strings.Cut(rest, " FROM "); ok && len(columns) > 60 {
			return "SELECT … FROM " + from
		}
	}
	return sql
}

var panel = template.Must(template.New("toolbar").Funcs(template.FuncMap{"short": shortSQL}).Parse(`<details id="foundry-toolbar">
<style{{with .Nonce}} nonce="{{.}}"{{end}}>
#foundry-toolbar{position:fixed;z-index:2147483647;right:0;bottom:0;max-width:100%;max-height:70vh;overflow:auto;background:#1d2327;color:#f0f0f1;font:12px/1.5 ui-monospace,monospace;text-align:left}
#foundry-toolbar summary{cursor:pointer;padding:6px 10px}
#foundry-toolbar section{padding:0 10px 10px}
#foundry-toolbar h2{font-size:13px;margin:8px 0 4px;color:#f0f0f1}
#foundry-toolbar table{border-collapse:collapse}
#foundry-toolbar td{border-top:1px solid #3c434a;padding:2px 8px 2px 0;vertical-align:top;white-space:pre-wrap}
#foundry-toolbar .warning{color:#f0b849}
</style>
<summary>Debug: {{.Status}} · {{.Total}} · {{.Count}} queries in {{.SQLTime}}{{if .Warnings}} <span class="warning">⚠ {{len .Warnings}}</span>{{end}}</summary>
<section>
<h2>Request</h2>
<div>{{.Method}} {{.Path}}</div>
{{with .Warnings}}<h2>Warnings</h2>{{range .}}<div class="warning">{{.}}</div>{{end}}{{end}}
<h2>SQL</h2>
<table>{{range .Queries}}<tr><td>{{.Duration}}</td><td>{{.Rows}} rows</td><td title="{{.SQL}}">{{short .SQL}}{{with .Error}} <span class="warning">{{.}}</span>{{end}}</td></tr>{{else}}<tr><td>No queries.</td></tr>{{end}}</table>
<h2>Templates</h2>
{{range .Templates}}<div>{{.}}</div>{{else}}<div>No templates.</div>{{end}}
</section>
</details>`))

func (p *recording) render(r *http.Request, status int, total time.Duration, nonce string) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	var warnings []string
	for sql, count := range p.shapes {
		if count >= repeated {
			warnings = append(warnings, strconv.Itoa(count)+" similar queries (N+1? try SelectRelated or PrefetchRelated): "+sql)
		}
	}
	for key, count := range p.identical {
		sql, _, _ := bytes.Cut([]byte(key), []byte{0})
		if count > 1 && p.shapes[string(sql)] < repeated {
			warnings = append(warnings, strconv.Itoa(count)+" identical queries: "+string(sql))
		}
	}
	slices.Sort(warnings)
	var out bytes.Buffer
	if err := panel.Execute(&out, map[string]any{
		"Nonce": nonce, "Status": status, "Method": r.Method, "Path": r.URL.Path,
		"Total": total.Round(10 * time.Microsecond), "SQLTime": p.sqlTime.Round(10 * time.Microsecond),
		"Count": p.count, "Queries": p.queries, "Templates": p.templates, "Warnings": warnings,
	}); err != nil {
		return nil
	}
	return out.Bytes()
}
