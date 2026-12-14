# Admin check catalog

This catalog lists every `admin.E*` check emitted by
`contrib/admin/checks.go`. The ID is stable; the rule text is the
actionable message shown by `check`. `TestAdminCheckCatalog` fails when
the source and this table drift apart.

Regenerate with `python3 tools/genadminchecks.py`.

| ID | Level | Rule |
|---|---|---|
| `admin.E001` | error | Admin model … is not registered in the ORM. |
| `admin.E002` | error | `ListDisplay` references an unknown field. |
| `admin.E004` | error | `SearchFields` references an unknown field. |
| `admin.E005` | warning | Inline on … has no label. |
| `admin.E006` | error | Inline … on … references unknown field …. |
| `admin.E007` | error | `Fieldsets` references an unknown field. |
| `admin.E008` | error | `Fields` references an unknown field. |
| `admin.E009` | error | `Exclude` references an unknown field. |
| `admin.E010` | error | `ReadOnlyFields` references an unknown field. |
| `admin.E121` | error | `ListEditable` references an unknown field. |
| `admin.E122` | error | Admin … lists … in ListEditable but not in ListDisplay. |
| `admin.E123` | error | Admin … cannot use the first ListDisplay column … in ListEditable. |
| `admin.E124` | error | `ListSelectRelated` references an unknown field. |
| `admin.E125` | error | Admin … lists non-relation field … in ListSelectRelated. |
| `admin.E126` | error | Admin … references unknown field … in DateHierarchy. |
| `admin.E127` | error | Admin … lists non-date field … in DateHierarchy. |
| `admin.E128` | error | Admin … references unknown field … in RawIdFields. |
| `admin.E129` | error | Admin … lists non-relation field … in RawIdFields. |
| `admin.E130` | error | Admin … lists unknown or non-relation field … in AutocompleteFields. |
| `admin.E131` | error | Admin … autocomplete field … targets a model without an admin. |
| `admin.E132` | error | Admin … autocomplete field … targets an admin without SearchFields. |
| `admin.E133` | error | Admin … lists … in ListDisplayLinks but not in ListDisplay. |
| `admin.E134` | error | Admin … lists … in SortableBy but not in ListDisplay. |
| `admin.E135` | error | Admin … lists … in RadioFields without choices. |
| `admin.E136` | error | Admin … prepopulates unknown field …. |
| `admin.E137` | error | Admin … prepopulates … from unknown field …. |
| `admin.E138` | error | Admin … registers action … more than once. |
| `admin.E139` | error | Admin … action … needs a label and a Run function. |
| `admin.E140` | error | Inline … on … has a negative Extra. |
| `admin.E141` | error | Inline … on … has MinNum greater than MaxNum. |
| `admin.E142` | error | Admin … repeats field … across fieldsets. |
| `admin.E143` | error | Admin … repeats … in ListDisplay. |
| `admin.E144` | error | Admin … registers inline … more than once. |
| `admin.E145` | error | Admin … registers an action without a name. |
| `admin.E146` | error | `ListFilter` repeats an entry. |
| `admin.E147` | error | `SearchFields` repeats an entry. |
| `admin.E148` | error | `Fields` repeats an entry. |
| `admin.E149` | error | `Exclude` repeats an entry. |
| `admin.E150` | error | `ReadOnlyFields` repeats an entry. |
| `admin.E151` | error | `ListEditable` repeats an entry. |
| `admin.E152` | error | `ListSelectRelated` repeats an entry. |
| `admin.E153` | error | `RawIdFields` repeats an entry. |
| `admin.E154` | error | `AutocompleteFields` repeats an entry. |
| `admin.E155` | error | `FilterHorizontal` repeats an entry. |
| `admin.E156` | error | `FilterVertical` repeats an entry. |
| `admin.E157` | error | `RadioFields` repeats an entry. |
| `admin.E158` | error | `ListDisplayLinks` repeats an entry. |
| `admin.E159` | error | `SortableBy` repeats an entry. |
| `admin.E160` | error | Admin … repeats fieldset name …. |
| `admin.E161` | error | Admin … action … is not a valid identifier. |
| `admin.E162` | error | Lists the same field in both `FilterHorizontal` and `FilterVertical`. |
| `admin.E163` | error | Lists the same field in both `RawIdFields` and `AutocompleteFields`. |
| `admin.E164` | error | Admin … lists … in both ListEditable and ListDisplayLinks. |
| `admin.E165` | error | Admin … prepopulates read-only field …. |
| `admin.E166` | error | Admin … lists non-editable field … in ListEditable. |
| `admin.E167` | error | Admin … lists relation … in ListEditable. |
| `admin.E168` | error | Admin … lists non-M2M field … in a filter widget. |
| `admin.E169` | error | Admin … cannot specify both Fields and Fieldsets. |
| `admin.E170` | error | Admin … cannot specify both Fields and Exclude. |
| `admin.E171` | error | Admin … lists excluded field … in Fieldsets. |
| `admin.E172` | error | Admin … lists field … in both Fields and Fieldsets. |
| `admin.E173` | error | Admin … prepopulates non-text field …. |
| `admin.E175` | error | Admin … prepopulates excluded field …. |
| `admin.E177` | error | Admin … lists read-only field … in ListEditable. |
| `admin.E178` | error | Admin … has an empty SearchFields entry. |
| `admin.E179` | error | Inline … on … has a negative MinNum/MaxNum. |
| `admin.E180` | error | Admin … repeats action label …. |
| `admin.E181` | error | Editable inline … on … has no fields. |
| `admin.E182` | error | Admin … action … has invalid LogAction …. |
| `admin.E183` | error | Admin … has an empty ListFilter entry. |
| `admin.E184` | error | Admin … DateHierarchy must be a direct field name. |
| `admin.E185` | error | Admin … action … has a negative BatchSize. |
| `admin.E187` | error | Lists the same field in both `RadioFields` and `filter widgets`. |
| `admin.E189` | error | Lists the same field in both `AutocompleteFields` and `filter widgets`. |
| `admin.E190` | error | Admin … uses an invalid SearchFields prefix in …. |
| `admin.E191` | error | Admin … prepopulates from excluded field …. |
| `admin.E192` | error | Admin … prepopulates from read-only field …. |
| `admin.E193` | error | Admin … prepopulates editable-in-list field …. |
| `admin.E194` | error | Admin … action … has invalid Permission …. |
| `admin.E195` | error | Inline … on … has invalid Permission …. |
| `admin.E196` | error | Admin … prepopulates … from itself. |
| `admin.E197` | error | Admin … has a fieldset with no fields. |
| `admin.E198` | error | Admin … prepopulates … from repeated source …. |
| `admin.E199` | error | Admin … action … has a whitespace-only label. |
| `admin.E200` | error | Inline on … has a whitespace-only label. |
| `admin.E201` | error | Admin … lists … in both Exclude and ReadOnlyFields. |
| `admin.E202` | error | Admin … SearchFields entry … ends with an empty lookup. |
| `admin.E203` | error | Admin … action … has a whitespace-only LogMessage. |
| `admin.E204` | error | Admin … searches relation … without a nested field. |
| `admin.E205` | error | Admin … prepopulates … without sources. |
| `admin.E206` | error | Admin … has a PrepopulatedFields entry without a target. |
| `admin.E207` | error | Admin … searches unknown nested field …. |
| `admin.E208` | error | Admin … prepopulates … from relation …. |
| `admin.E210` | error | Admin … searches unknown deep field …. |
| `admin.E211` | warning | Admin … delete action … does not require confirmation. |
| `admin.E212` | warning | Admin … filters on TextField …; this may be expensive. |
| `admin.E213` | error | Lists the same field in both `RadioFields` and `ReadOnlyFields`. |
| `admin.E214` | error | Lists the same field in both `filter widgets` and `ReadOnlyFields`. |
| `admin.E215` | error | Lists the same field in both `RawIdFields` and `ReadOnlyFields`. |
| `admin.E216` | error | Lists the same field in both `AutocompleteFields` and `ReadOnlyFields`. |
| `admin.E217` | error | Admin … prepopulates field … outside the form. |
| `admin.E218` | warning | Admin … edits TextField … in the changelist. |
| `admin.E219` | warning | Inline … on … renders more extra rows than MaxNum. |
| `admin.E220` | error | Lists the same field in both `AutocompleteFields` and `RadioFields`. |
| `admin.E221` | error | Admin … lists M2M field … in ListFilter. |
| `admin.E222` | error | Admin … searches M2M field … without a nested lookup. |
| `admin.E223` | warning | Admin … filters relation … whose target has no admin. |
| `admin.E224` | error | Admin … search path … ends in a relation. |
| `admin.E225` | error | Admin … searches unsupported field …. |
| `admin.E226` | error | Admin … lists unsupported field … in ListEditable. |
| `admin.E227` | error | Lists the same field in both `filter widgets` and `Exclude`. |
| `admin.E228` | error | Lists the same field in both `raw/autocomplete fields` and `Exclude`. |
| `admin.E229` | error | Lists the same field in both `RadioFields` and `Exclude`. |
| `admin.E230` | error | Admin … searches inside unsupported field …. |
| `admin.E231` | error | Admin … searches inside unsupported field …. |
| `admin.E232` | warning | Admin … edits unique field … in the changelist. |
| `admin.E233` | warning | Admin … edits DateHierarchy field … in the changelist. |
| `admin.E234` | warning | Admin … labels …, which is not in ListDisplay. |
| `admin.E235` | warning | Admin … customises …, which is not in ListDisplay. |
| `admin.E236` | warning | Admin … selects related field …, which is not in ListDisplay. |
| `admin.E237` | warning | Admin … overrides …, which matches no field or field type. |
| `admin.E238` | error | Admin … has a negative ListPerPage. |
| `admin.E239` | error | Admin … has a negative ListMaxShowAll. |
| `admin.E240` | error | Admin … has an empty Ordering entry. |
| `admin.E241` | error | Admin … references unknown field … in Ordering. |
| `admin.E242` | error | Admin … orders by M2M field …. |
| `admin.E243` | error | Admin … lists non-field column … in SortableBy. |
| `admin.E244` | error | Admin … has a whitespace-only fieldset name. |
| `admin.E245` | error | Admin … has a whitespace-only fieldset field name. |
| `admin.E246` | error | Inline … on … has invalid Style …. |
| `admin.E247` | warning | Inline … on … links to a model without an admin. |
| `admin.E248` | warning | Inline … on … enables CanDelete but is not editable. |
| `admin.E249` | error | Admin … lists … in ListDisplay without a field or DisplayFuncs entry. |
| `admin.E250` | warning | Admin … action … logs additions but runs on selected objects. |
| `admin.E251` | warning | Inline … on … renders extra rows but is not editable. |
| `admin.E252` | warning | Admin … has a whitespace-only VerboseName. |
| `admin.E253` | warning | Admin … has a whitespace-only EmptyValueDisplay. |
| `admin.E254` | error | Admin … caps ListMaxShowAll below ListPerPage. |
| `admin.E255` | warning | Inline … on … sets MinNum but is not editable. |
| `admin.E256` | warning | Inline … on … sets MaxNum but is not editable. |
| `admin.E257` | warning | Admin … uses a text search operator on non-text field …. |
| `admin.E258` | warning | Inline … on … links to a custom inline without a model. |
| `admin.E259` | warning | Admin … has a nil DisplayFuncs entry for …. |
| `admin.E260` | warning | Admin … has an empty FieldOverrides entry for …. |
| `admin.E261` | error | Inline … on … repeats field …. |
| `admin.E262` | warning | Admin … overrides read-only field …. |
| `admin.E263` | warning | Admin … overrides excluded field …. |
| `admin.E264` | warning | Admin … lists M2M field … in ListDisplay without DisplayFuncs. |
| `admin.E265` | warning | Admin … links M2M field … without DisplayFuncs. |
| `admin.E266` | error | Admin … lists editable=false field … in ListEditable. |
| `admin.E267` | warning | Admin … edits file field … in the changelist. |
| `admin.E268` | warning | Admin … filters file field … as text. |
| `admin.E269` | warning | Admin … includes lookup … in SearchFields; use an operator prefix. |
| `admin.E270` | warning | Inline … on … has Permission … for another model. |
| `admin.E271` | warning | Admin … action … has Permission … for another model. |
| `admin.E272` | warning | Admin … action … has non-standard Permission …. |
| `admin.E273` | warning | Admin … edits … in ListEditable, so its DisplayFuncs is ignored. |
| `admin.E274` | warning | Admin … cannot show all results when ListMaxShowAll equals ListPerPage. |
| `admin.E275` | warning | Admin … overrides list-editable field …; the changelist editor ignores the override. |
| `admin.E276` | warning | Admin … uses contains search on non-text field …. |
| `admin.E277` | warning | Inline … on … enables CanDelete with a fixed row count. |
| `admin.E278` | warning | Admin … lists read-only field … outside Fields. |
| `admin.E279` | warning | Admin … lists read-only field … outside Fieldsets. |
| `admin.E280` | warning | Inline … on … includes its parent foreign key …. |
| `admin.E281` | warning | Inline … on … has no model, render function or fields. |
| `admin.E282` | warning | Admin … has a whitespace-only fieldset Classes. |
| `admin.E283` | warning | Admin … has a whitespace-only fieldset Description. |
| `admin.E284` | warning | Admin … has a whitespace-only field Classes. |
| `admin.E285` | warning | Admin … has a whitespace-only field Description. |
| `admin.E286` | warning | Admin … has a whitespace-only DisplayLabels value for …. |
| `admin.E287` | error | Admin … has an empty attribute name in FieldOverrides …. |
| `admin.E288` | error | Admin … has whitespace in FieldOverrides attribute …. |
| `admin.E289` | warning | Admin … prepopulates … from non-text field …. |
| `admin.E290` | warning | Admin … uses inline event handler attribute …. |
| `admin.E291` | warning | Admin … uses a javascript: value in FieldOverrides attribute …. |
| `admin.E292` | warning | Admin … uses a dangerous URL scheme in FieldOverrides attribute …. |
| `admin.E293` | warning | Admin … uses a CSS expression in FieldOverrides style. |
| `admin.E294` | warning | Admin … lists raw … field … in ListDisplay without DisplayFuncs. |
| `admin.E295` | warning | Admin … uses an SVG data URI in FieldOverrides attribute …. |
| `admin.E296` | warning | Admin … uses srcdoc in FieldOverrides. |
| `admin.E298` | warning | Inline … on … sets Style but is not editable. |
| `admin.E299` | error | Admin … overrides the form field name in FieldOverrides …. |
| `admin.E300` | warning | Admin … overrides the input type in FieldOverrides …. |
| `admin.E301` | warning | Admin … overrides the input value in FieldOverrides …. |
| `admin.E302` | warning | Admin … overrides the input id in FieldOverrides …. |
| `admin.E303` | warning | Admin … sets an empty aria-label in FieldOverrides …. |
| `admin.E304` | warning | Admin … sets both disabled and required in FieldOverrides …. |
| `admin.E305` | warning | Admin … sets both disabled and readonly in FieldOverrides …. |
| `admin.E306` | warning | Admin … sorts … by its raw value despite DisplayFuncs. |
| `admin.E307` | warning | Admin … sorts relation … by its raw ID. |
| `admin.E308` | warning | Admin … sorts unsupported field … in SortableBy. |
| `admin.E309` | warning | Admin … sorts TextField … in SortableBy. |
| `admin.E310` | warning | Admin … delete action … does not require a delete permission. |
| `admin.E311` | warning | Admin … change action … does not require a change permission. |
| `admin.E312` | warning | Inline … on … has a non-view/change Permission …. |
| `admin.E313` | warning | Editable inline … on … uses a view permission. |
| `admin.E314` | warning | Admin … add action … does not require an add permission. |
| `admin.E315` | warning | Admin … action … requires an add permission but does not log additions. |
| `admin.E316` | warning | Admin … action … requires a delete permission but does not log deletions. |
| `admin.E317` | warning | Admin … has a very large ListPerPage (…). |
| `admin.E318` | warning | Admin … has a very large ListMaxShowAll (…). |
| `admin.E319` | warning | Inline … on … renders extra rows despite a fixed row count. |
| `admin.E320` | warning | Admin … has an empty DisplayLabels value for …. |
| `admin.E321` | warning | Admin … filters … field … as text. |
| `admin.E322` | warning | Admin … filters … field … as text. |
| `admin.E323` | warning | Admin … searches … field … as exact text. |
| `admin.E324` | warning | Admin … searches … field … as exact text. |
| `admin.E325` | warning | Admin … sorts … field … in SortableBy. |
| `admin.E326` | warning | Admin … sorts file field … in SortableBy. |
| `admin.E327` | warning | Admin … searches boolean field … as exact text. |
| `admin.E328` | warning | Admin … searches file field … as exact text. |
| `admin.E329` | warning | Admin … edits unsupported TimeField … in the changelist. |
| `admin.E330` | warning | Admin … searches numeric field … as exact text. |
| `admin.E331` | warning | Admin … delete action … has no permission. |
| `admin.E332` | warning | Admin … sets a whitespace-only class in FieldOverrides …. |
| `admin.E333` | warning | Admin … sets a whitespace-only placeholder in FieldOverrides …. |
| `admin.E334` | warning | Admin … sets a whitespace-only title in FieldOverrides …. |
| `admin.E335` | warning | Admin … sets a whitespace-only alt in FieldOverrides …. |
| `admin.E336` | warning | Admin … sets an empty role in FieldOverrides …. |
| `admin.E337` | warning | Admin … sets positive tabindex … in FieldOverrides …. |
| `admin.E338` | warning | Admin … sets a non-integer tabindex … in FieldOverrides …. |
| `admin.E339` | warning | Admin … sets an empty aria-describedby in FieldOverrides …. |
| `admin.E340` | warning | Admin … sets an empty aria-labelledby in FieldOverrides …. |
| `admin.E341` | warning | Admin … sets aria-hidden to … in FieldOverrides …; use true or false. |
| `admin.E342` | warning | Admin … sets invalid inputmode … in FieldOverrides …. |
| `admin.E343` | warning | Admin … sets an empty autocomplete in FieldOverrides …. |
| `admin.E344` | warning | Admin … sets invalid dir … in FieldOverrides …. |
| `admin.E345` | error | Admin … references unknown field … in ListFilter. |
