package ops

import "github.com/rroblf01/foundry/v3"

// Article demonstrates a themed admin with masked fields and a dry-run action.
type Article struct {
	foundry.Model
	Title     string `foundry:"CharField,max_length=160"`
	Body      string `foundry:"TextField,blank"`
	Internal  string `foundry:"CharField,max_length=100,blank"`
	Published bool   `foundry:"BooleanField,default=false"`
}

func (Article) Meta() foundry.Meta { return foundry.Meta{TableName: "ops_articles"} }
