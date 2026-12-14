package blog

import "github.com/rroblf01/foundry/v3"

var URLs = foundry.Patterns(
	foundry.Path("", Index, "blog:index"),
	foundry.Path("<slug:slug>/", Detail, "blog:detail"),
)
