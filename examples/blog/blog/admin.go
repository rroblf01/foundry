package blog

import "github.com/rroblf01/foundry/v3/contrib/admin"

func init() {
	_ = admin.Register[Post](admin.Options{
		VerboseName:  "Posts",
		ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
		ListFilter:   []string{"Published"},
		SearchFields: []string{"Title", "Body"},
		Ordering:     []string{"-Created"},
	})
}
