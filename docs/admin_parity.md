# Django admin check parity matrix

Reference: Django 5.2 `django/contrib/admin/checks.py` (83 checks: 82 `E*`
and 1 `W*`). Foundry uses
its own stable `admin.E*` numbering, so the table maps Django checks by
behaviour instead of by number.

`docs/admin_checks.md` remains the authoritative list of Foundry checks.

## Status legend

- **covered**: Foundry emits a check with the same semantics.
- **typed**: the equivalent value is a Go type (slice, map, bool, int or
  struct), so the Django runtime type check is enforced at compile time.
- **divergence**: deliberate difference documented in `docs/parity_audit.md`.
- **n/a**: Django-framework wiring with no Foundry counterpart because the
  template engine and middleware pipeline are fixed.

## Matrix

| Django | Rule | Foundry equivalent | Status |
|---|---|---|---|
| `admin.E001` | raw_id_fields is a sequence. | typed []string | typed |
| `admin.E002` | raw_id_fields entry exists. | E128 | covered |
| `admin.E003` | raw_id field is a ForeignKey or ManyToMany. | E129 | covered |
| `admin.E004` | fields and fieldsets are mutually exclusive. | E169 | covered |
| `admin.E005` | fields has no duplicates. | E148 | covered |
| `admin.E006` | fields entries exist. | E008 | covered |
| `admin.E007` | fieldsets entries exist. | E007 | covered |
| `admin.E008` | fieldset field entries exist. | E007 | covered |
| `admin.E009` | fieldset item is a 2-tuple. | Fieldset struct | typed |
| `admin.E010` | fieldset options are a dictionary. | Fieldset struct | typed |
| `admin.E011` | fieldset options contain fields. | Fieldset struct | typed |
| `admin.E012` | fieldset fields are unique. | E142 | covered |
| `admin.E013` | fields cannot include an explicit-through ManyToMany. | Intentional divergence | divergence |
| `admin.E014` | exclude is a sequence. | typed []string; E149 | typed |
| `admin.E015` | exclude has no duplicates. | E149 | covered |
| `admin.E016` | form subclasses BaseModelForm. | typed Form interface | typed |
| `admin.E017` | filter_vertical is a sequence. | typed []string; E156 | typed |
| `admin.E018` | filter_horizontal is a sequence. | typed []string; E155 | typed |
| `admin.E019` | filter widgets reference ManyToMany fields. | E168 | covered |
| `admin.E020` | filter widgets cannot use an explicit-through ManyToMany. | Intentional divergence | divergence |
| `admin.E021` | radio_fields is a dictionary. | typed map/slice; E157 | typed |
| `admin.E022` | radio_fields keys exist. | E135 | covered |
| `admin.E023` | radio_fields only use known layouts. | typed RadioLayout | typed |
| `admin.E024` | radio_fields values are HORIZONTAL or VERTICAL. | typed RadioLayout | typed |
| `admin.E025` | view_on_site is a boolean or callable. | typed func | typed |
| `admin.E026` | prepopulated_fields is a dictionary. | typed map; E206 | typed |
| `admin.E027` | prepopulated target exists. | E136/E173 | covered |
| `admin.E028` | prepopulated target is not a relation/date. | E173/E208 | covered |
| `admin.E029` | prepopulated value is a sequence. | typed []string; E205 | typed |
| `admin.E030` | prepopulated sources exist. | E137 | covered |
| `admin.E031` | ordering is a sequence. | typed []string; E240 | typed |
| `admin.E032` | ordering cannot mix '?' with other fields. | Intentional divergence | divergence |
| `admin.E033` | ordering random marker must stand alone. | Intentional divergence | divergence |
| `admin.E034` | readonly_fields is a sequence. | typed []string; E150 | typed |
| `admin.E035` | readonly_fields names are fields or callables. | E010; callables via DisplayFuncs (E249/E235) | divergence |
| `admin.E036` | autocomplete_fields is a sequence. | typed []string; E154 | typed |
| `admin.E037` | autocomplete field exists. | E130 | covered |
| `admin.E038` | autocomplete field is a relation. | E130 | covered |
| `admin.E039` | autocomplete target has an admin. | E131 | covered |
| `admin.E040` | autocomplete target defines search fields. | E132 | covered |
| `admin.E101` | save_as is a boolean. | typed bool | typed |
| `admin.E102` | save_on_top is a boolean. | typed bool | typed |
| `admin.E103` | inlines is a sequence. | typed []Inline | typed |
| `admin.E104` | inline entries are inline admin types. | typed Inline struct | typed |
| `admin.E105` | inline entries define a model or custom renderer. | E258/E281 | covered |
| `admin.E106` | inline model exists and is registered. | E001/E006 | covered |
| `admin.E107` | list_display is a sequence. | typed []string; E002/E143 | typed |
| `admin.E108` | list_display entries are fields or display callables. | E002/E249 | covered |
| `admin.E109` | list_display avoids plain M2M fields. | E264/E294 | covered |
| `admin.E110` | list_display_links is a subset of list_display. | E133 | covered |
| `admin.E111` | list_display_links entries exist in list_display. | E133 | covered |
| `admin.E112` | list_filter is a sequence. | typed []string; E183 | typed |
| `admin.E113` | list_filter entries are fields or filter classes. | typed field names | typed |
| `admin.E114` | list_filter tuples do not use FieldListFilter subclasses. | typed field names | typed |
| `admin.E115` | list_filter tuples have a valid shape. | typed field names | typed |
| `admin.E116` | list_filter entries reference existing fields. | E345 | covered |
| `admin.E117` | list_select_related is a boolean or sequence. | typed bool/[]string; E124/E125 | typed |
| `admin.E118` | list_per_page is an integer. | typed int; E238 | typed |
| `admin.E119` | list_max_show_all is an integer. | typed int; E239 | typed |
| `admin.E120` | list_editable is a sequence. | typed []string; E151 | typed |
| `admin.E121` | list_editable entry exists. | E121 | covered |
| `admin.E122` | list_editable entry is in list_display. | E122 | covered |
| `admin.E123` | list_editable and list_display_links do not overlap. | E164 | covered |
| `admin.E124` | list_editable avoids the first list_display column. | E123 | covered |
| `admin.E125` | list_editable fields are editable and not primary keys. | E166 | covered |
| `admin.E126` | search_fields is a sequence. | typed []string; E178/E202 | typed |
| `admin.E127` | date_hierarchy exists. | E126 | covered |
| `admin.E128` | date_hierarchy is a date field. | E127 | covered |
| `admin.E129` | actions define name, label and callable. | E139/E145 | covered |
| `admin.E130` | action names are unique. | E138/E180 | covered |
| `admin.E201` | inline excludes cannot contain the parent foreign key. | E280 | covered |
| `admin.E202` | inline has a foreign key to the parent model. | Resolved by InlineFor; E006/E281 | covered |
| `admin.E203` | inline extra is an integer. | typed int; E140 | typed |
| `admin.E204` | inline max_num is an integer or null. | typed int; E179/E141 | typed |
| `admin.E205` | inline min_num is an integer or null. | typed int; E179 | typed |
| `admin.E206` | inline formset subclasses BaseModelFormSet. | typed formset hooks | typed |
| `admin.E402` | Django template backend is configured. | n/a: no Django template stack | n/a |
| `admin.E403` | Django template backend is configured. | n/a: no Django template stack | n/a |
| `admin.E404` | Django template context processors are configured. | n/a: no Django template stack | n/a |
| `admin.E408` | AuthenticationMiddleware is installed. | n/a: fixed middleware pipeline | n/a |
| `admin.E409` | MessageMiddleware is installed. | n/a: no messages middleware | n/a |
| `admin.E410` | SessionMiddleware is installed. | n/a: sessions are built in | n/a |
| `admin.W411` | request context processor is enabled. | n/a: no Django template stack | n/a |

## Result

- Checks audited: **83**.
- Covered by a Foundry check: **36**.
- Enforced by Go types at compile time: **35**.
- Documented divergences: **5**.
- Not applicable to Foundry's architecture: **7**.

No audited Django check is left without a Foundry equivalent, a
compile-time guarantee, a documented divergence or an explicit n/a.
`TestAdminCheckCatalog` keeps the Foundry side of this matrix in sync.
