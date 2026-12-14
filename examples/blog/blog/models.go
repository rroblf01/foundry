package blog

import (
	"time"

	"github.com/rroblf01/foundry/v2"
)

// Post is the sample blog entry.
type Post struct {
	foundry.Model
	Title     string    `foundry:"CharField,max_length=200"`
	Slug      string    `foundry:"SlugField,unique"`
	Body      string    `foundry:"TextField,blank"`
	Published bool      `foundry:"BooleanField,default=false"`
	Created   time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (Post) Meta() foundry.Meta {
	return foundry.Meta{
		TableName:   "blog_posts",
		Ordering:    []string{"-Created"},
		VerboseName: "post",
	}
}
