package forms

// DefaultCSS contains accessible, dependency-free styles for rendered forms
// and simple CRUD pages. Projects can include it in a <style> tag or copy it
// into a static stylesheet.
const DefaultCSS = `
:root { color-scheme: light dark; --forms-bg: #ffffff; --forms-fg: #1f2937; --forms-muted: #596579; --forms-border: #b8c2ce; --forms-accent: #2563eb; --forms-primary: #1d4ed8; --forms-danger: #b42318; --forms-danger-bg: #b42318; }
@media (prefers-color-scheme: dark) { :root { --forms-bg: #111827; --forms-fg: #e5edf5; --forms-muted: #a8b6c5; --forms-border: #4b5563; --forms-accent: #93c5fd; --forms-primary: #2563eb; --forms-danger: #fca5a5; --forms-danger-bg: #b42318; } }
body { font-family: system-ui, -apple-system, "Segoe UI", sans-serif; line-height: 1.5; color: var(--forms-fg); background: var(--forms-bg); }
.crud-container { max-width: 52rem; margin: 2.5rem auto; padding: 0 1rem; }
.crud-header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 1rem; margin-bottom: 1.25rem; }
.crud-actions { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; }
.button { display: inline-block; padding: .45rem .85rem; border-radius: 6px; background: var(--forms-primary); color: #fff; text-decoration: none; border: 1px solid transparent; font: inherit; cursor: pointer; }
.button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-visible { outline: 3px solid var(--forms-accent); outline-offset: 2px; }
.button.secondary { background: transparent; color: var(--forms-fg); border-color: var(--forms-border); }
.button.danger { background: var(--forms-danger-bg); }
.form-row { margin: 0 0 1rem; }
.crud-search { display: flex; flex-wrap: wrap; gap: .5rem; align-items: end; margin: 1rem 0; }
.crud-search .search-field { flex: 1 1 14rem; display: flex; flex-direction: column; gap: .25rem; }
.crud-search input { width: 100%; box-sizing: border-box; padding: .5rem .65rem; border: 1px solid var(--forms-border); border-radius: 6px; background: var(--forms-bg); color: var(--forms-fg); font: inherit; }
.form-row label { display: block; font-weight: 650; margin-bottom: .3rem; }
.form-row input[type=text], .form-row input[type=email], .form-row input[type=password], .form-row input[type=number], .form-row input[type=date], .form-row input[type=time], .form-row input[type=url], .form-row select, .form-row textarea { width: 100%; box-sizing: border-box; padding: .55rem .65rem; border: 1px solid var(--forms-border); border-radius: 6px; background: var(--forms-bg); color: var(--forms-fg); font: inherit; }
.form-row input[type=checkbox] { width: auto; margin-right: .4rem; }
.help { margin: .25rem 0 0; color: var(--forms-muted); font-size: .9rem; }
.errorlist { margin: .3rem 0 0; padding-left: 1.2rem; color: var(--forms-danger); }
.errorlist.nonfield { padding: .65rem .9rem; border: 1px solid var(--forms-danger); border-radius: 6px; list-style: none; margin-bottom: 1rem; }
.crud-table { width: 100%; border-collapse: collapse; margin: 1rem 0; }
.crud-table caption { text-align: left; margin-bottom: .5rem; color: var(--forms-muted); }
.crud-table th, .crud-table td { padding: .65rem .7rem; border-bottom: 1px solid var(--forms-border); text-align: left; }
.muted { color: var(--forms-muted); }
.pager { display: flex; gap: .75rem; align-items: center; margin-top: 1rem; }
.messages { list-style: none; padding: 0; margin: 0 0 1rem; }
.message { padding: .65rem .85rem; border: 1px solid var(--forms-border); border-left: 4px solid var(--forms-accent); border-radius: 6px; margin-bottom: .5rem; }
`
