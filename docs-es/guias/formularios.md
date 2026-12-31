---
description: Crea formularios y ModelForms, valida datos, maneja errores, construye formsets anidados y sube archivos de forma segura.
---

# Formularios y validación

> Crea formularios y ModelForms, valida datos, maneja errores, construye formsets anidados y sube archivos de forma segura.

!!! abstract "Archivos que vas a crear o modificar"
    - `blog/forms.go` — define el formulario con campos tipados y validación.
    - `blog/views.go` — vincula la petición con `BindRequest`, valida y guarda.
    - `blog/templates/blog/formulario.html` — pinta el formulario con `{{ form.AsDiv|safe }}` y `{% csrf_token %}`.
    - `blog/urls.go` — ruta GET/POST del formulario.
    - `media/` — destino local de los archivos subidos con `FileField`/`ImageField`.

## 1. Formulario básico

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

En la plantilla, `{{ form.AsDiv|safe }}` renderiza las filas con etiquetas, ayudas y errores. `AsP`, `AsUl` y `AsTable` generan los otros layouts estilo Django, `FieldDiv`/`FieldP`/`FieldUl`/`FieldTable` renderizan un solo campo y `NonFieldErrors` pinta los errores no asociados a campos. Para control total itera `form.BoundFields`, cuyos `BoundField` exponen `Name`, `HTMLName`, `ID`, `LabelTag`, `Widget`, `Help`, `Required`, `Disabled`, `Value`, `Values`, `Errors` y `HasErrors`. `forms.DefaultCSS` incluye estilos accesibles claro/oscuro para estas clases, y los formularios imprimen `Field.Label` o derivan etiquetas legibles del nombre del campo.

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

## 2. ModelForm tipado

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

`ModelForm` reutiliza las reglas del modelo: longitudes, choices, relaciones, validaciones y `unique`. Puedes añadir hooks `FormfieldForForeignKey`, `FormfieldForManyToMany`, `FormfieldForChoiceField` o `FieldOverrides` en el admin.

## 3. FormSets e inlines anidadas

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

Los formsets gestionan `TOTAL_FORMS`, `INITIAL_FORMS`, `MIN_NUM_FORMS`, `MAX_NUM_FORMS` y el checkbox `DELETE`; validan todos los formularios y errores de gestión. En el admin las inlines anidadas se configuran con `Inline.Nested`.

## 4. Subidas grandes y archivos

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

Los campos de archivo validan extensión, tamaño y dimensiones de imagen (si se configuran). El almacenamiento puede ser disco, memoria o S3. En formularios HTML normales usa `enctype="multipart/form-data"` y el binding multipart estándar funciona automáticamente.

## 5. Más ejemplos: vista completa de un formulario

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

## Campos de Django: booleanos nulos, fechas con selects, multivalor y clean de formsets

```go
form := forms.New(
	forms.NullBooleanField("subscribed"), // nil, true o false
	forms.Date("born", forms.SelectDateWidget(1990, 1991), forms.Required()),
	forms.MultiValueField("phone",
		[]*forms.Field{forms.Char("code"), forms.Char("number")},
		func(v []any) (any, error) { return fmt.Sprint(v[0], "-", v[1]), nil },
		forms.Decompress(splitPhone)), // se envía como phone_0, phone_1
	forms.Char("name", forms.Required(), forms.ErrorMessages(map[string]string{"required": "Dinos tu nombre."})),
)

formset.Clean(func(fs *forms.FormSet) error { return errors.New("Los títulos deben ser distintos.") })
formset.IsValid()       // false
formset.NonFormErrors() // lo muestra AsDiv
```

`ModelForm` ejecuta `Meta.Validators` en `IsValid`. El método `Validate` del modelo necesita el objeto, así que `Save` añade sus errores al formulario. Un `URLField` acepta `example.com` y guarda `https://example.com`; un booleano nulable se muestra como select.
