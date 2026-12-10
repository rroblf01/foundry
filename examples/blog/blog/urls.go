package blog

import "github.com/rroblf01/foundry"

var URLs = foundry.Patterns(
	foundry.Path("", Index, "blog:index"),
	foundry.Path("<slug:slug>/", Detail, "blog:detail"),
)
