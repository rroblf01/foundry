package blog

import (
	"net/http"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

func Index(w http.ResponseWriter, r *web.Request) {
	posts, err := foundry.Objects[Post]().
		Filter("Published", true).
		OrderBy("-Created").
		All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	views.Render(w, r, "blog/index.html", foundry.D{
		"title": "Blog",
		"posts": posts,
	})
}

func Detail(w http.ResponseWriter, r *web.Request) {
	post, err := foundry.Objects[Post]().Get(r.Context(), "Slug", r.Param("slug"))
	if !views.GetObjectOr404(w, r, err) {
		return
	}
	views.Render(w, r, "blog/detail.html", foundry.D{
		"title": post.Title,
		"post":  post,
	})
}
