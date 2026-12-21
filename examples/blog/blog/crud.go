package blog

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

// CRUDURLs is the public server-rendered CRUD for posts used by the blog demo
// and the Playwright accessibility smoke tests.
var CRUDURLs = views.CRUD[Post](views.CRUDOptions[Post]{
	Namespace:    "posts",
	Queryset:     func(*web.Request) *orm.QuerySet[Post] { return foundry.Objects[Post]().OrderBy("-ID") },
	PerPage:      10,
	SearchFields: []string{"Title", "Slug", "Body"},
})
