---
description: Create forms and ModelForms, validate data, handle errors, build nested formsets, and securely upload files.
---

# Forms and validation

> Create forms and ModelForms, validate data, handle errors, build nested formsets, and securely upload files.

!!! abstract "Files that you are going to create or modify"
    - `blog/forms.go` — defines the form with typed fields and validation.
    - `blog/views.go` — links the request to `BindRequest`, validates and saves.
    - `blog/templates/blog/formulario.html` — renders the form with `{{ form.AsDiv|safe }}` and `{% csrf_token %}`.
    - `blog/urls.go` — GET/POST path of the form.
    - `media/` — local destination of files uploaded with `FileField`/`ImageField`.

Basic Form. Asp programming.

```go
func contacto(w http.ResponseWriter, r *foundry.Request) {
    form := forms.New(
        forms.Char("Nombre", forms.Required(), forms.MaxLength(80)),
        forms.Email("Email", forms.Required()),
        forms.ChoiceField("Asunto", forms.Options(
            forms.Choice{Value: "ventas", Label: "Ventas"},
            forms.Choice{Value: "soporte", Label: "Soporte"},
        )),
        forms.Text("Mensaje", forms.Required(), forms.MinLength(10)),
    )
    if r.Method == http.MethodPost {
        _ = form.BindRequest(r.Request)
        if form.IsValid() {
            datos := form.CleanedData()
            // procesar datos...
            views.Redirect(w, r, "/gracias/", false)
            return
        }
    }
    views.Render(w, r, "contacto.html", foundry.D{"form": form})
}
```

In the template, `{{ form.AsDiv|safe }}` renders the rows with labels, help, and errors. `AsP`, `AsUl` and `AsTable` produce the other Django-style layouts, `FieldDiv`/`FieldP`/`FieldUl`/`FieldTable` render one field, and `NonFieldErrors` renders non-field messages. For full control iterate `form.BoundFields`, whose `BoundField` exposes `Name`, `HTMLName`, `ID`, `LabelTag`, `Widget`, `Help`, `Required`, `Disabled`, `Value`, `Values`, `Errors` and `HasErrors`. `forms.DefaultCSS` provides accessible light/dark styles for these classes, and forms print assigned `Field.Label` values or derive readable labels from field names.

```html
{% csrf_token %}
{% for field in form.BoundFields %}
  <div class="form-row{% if field.HasErrors %} has-error{% endif %}">
    {{ field.LabelTag|safe }}
    {{ field.Widget|safe }}
    {% if field.Help %}<p class="help">{{ field.Help }}</p>{% endif %}
    {% if field.HasErrors %}<ul class="errorlist">{% for error in field.Errors %}<li>{{ error }}</li>{% endfor %}</ul>{% endif %}
  </div>
{% endfor %}
```

## 2. Typed ModelForm

```go
func editarPost(w http.ResponseWriter, r *foundry.Request, post *Post) error {
    form, err := forms.NewModelForm[Post]("Title", "Slug", "Body", "Published")
    if err != nil { return err }
    if post != nil {
        form.SetInitialModel(r.Context(), post)
    }
    if r.Method == http.MethodPost {
        if err := form.BindRequest(r.Request); err != nil { return err }
        if form.IsValid() {
            dst := post
            if dst == nil { dst = new(Post) }
            if err := form.Save(r.Context(), dst); err != nil { return err }
            // redirigir
        }
    }
    return nil
}
```

`ModelForm` reuses the rules of the model: lengths, choices, relationships, validations, and `unique`. You can add `FormfieldForForeignKey`, `FormfieldForManyToMany`, `FormfieldForChoiceField` or `FieldOverrides` hooks in the admin.

## 3. FormSets and nested inlines

```go
// FormSet de forms normales
lineas := forms.NewFormSet("lineas", func() *forms.Form {
    return forms.New(forms.Char("Descripcion", forms.Required()), forms.Integer("Cantidad", forms.Required()))
}, 2)

// ModelFormSet tipado
tareas, err := forms.NewModelFormSet[Tarea]("tareas", 1, "Titulo", "Hecha")
tareas.SetCanDelete(true)
tareas.SetLimits(0, 20)

// FormSet inline anidado (usado también por el admin)
notas, err := forms.NewInlineFormSet[Nota]("Item", "notas", 1)
comentarios, err := forms.NewInlineFormSet[Comentario]("Nota", "notas-0-comentarios", 1)
notas.AddNested(0, comentarios)
```

The formsets manage `TOTAL_FORMS`, `INITIAL_FORMS`, `MIN_NUM_FORMS`, `MAX_NUM_FORMS` and the `DELETE` checkbox; they validate all forms and management errors. In the admin, the nested inlines are configured with `Inline.Nested`.

## 4. Large uploads and files

```go
type Documento struct {
    foundry.Model
    Titulo  string `foundry:"CharField,max_length=120"`
    Archivo string `foundry:"FileField,upload_to=documentos"`
    Imagen  string `foundry:"ImageField,upload_to=imagenes"`
}
```

```go
// En un handler multipart grande:
if err := form.BindStreamingRequest(r.Request); err != nil { ... }
defer form.Close()

// O directamente hacia almacenamiento (devuelve nombre y bytes escritos):
storage := files.NewFileSystemStorage("media", "/media/")
key, written, err := files.StreamToStorage(storage, "documentos", r.Body)
_, _ = key, written
```

File fields validate file extension, size and image dimensions (if configured). Storage can be disk, memory, or S3. In normal HTML forms, use `enctype="multipart/form-data"` and the standard multipart binding works automatically.

## 5. More examples: full view of a form

### `blog/forms.go`

```go title="blog/forms.go"
type ContactoForm struct {
    *forms.Form
}

func NuevoContactoForm() *ContactoForm {
    return &ContactoForm{Form: forms.New(
        forms.Char("Nombre", forms.Required()),
        forms.Email("Email", forms.Required()),
        forms.ChoiceField("Asunto", forms.Options(
            forms.Choice{Value: "ventas", Label: "Ventas"},
            forms.Choice{Value: "soporte", Label: "Soporte"},
        )),
        forms.Text("Mensaje", forms.Required()),
    )}
}
```

### `blog/views.go`

```go title="blog/views.go"
func Contacto(w http.ResponseWriter, r *web.Request) {
    form := NuevoContactoForm()
    if r.Method == http.MethodPost {
        if err := form.BindRequest(r.Request); err != nil {
            web.BadRequest(w, r, "No se pudo leer el formulario.")
            return
        }
        if form.IsValid() {
            // form.CleanedData() contiene los valores convertidos.
            messages.Success(r.Request, "¡Gracias! Te responderemos pronto.")
            views.Redirect(w, r, "/contacto/", false)
            return
        }
    }
    views.Render(w, r, "blog/formulario.html", foundry.D{"form": form})
}
```

```html title="blog/templates/blog/formulario.html"
{% extends "base.html" %}
{% block content %}
<h1>Contacto</h1>
<form method="post">
  {% csrf_token %}
  {{ form.AsDiv|safe }}
  <button type="submit">Enviar</button>
</form>
{% endblock %}
```

