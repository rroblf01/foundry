package migrations

import "github.com/rroblf01/foundry/v2/migrations"

func init() {
	migrations.Register("blog", "0001_initial", []migrations.Operation{
		migrations.CreateModel{
			Name:  "Post",
			Table: "blog_posts",
			Fields: []migrations.FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
				{Name: "Title", Column: "title", Type: "CharField", SQLType: "varchar(200)", MaxLength: 200},
				{Name: "Slug", Column: "slug", Type: "SlugField", SQLType: "varchar(50)", Unique: true},
				{Name: "Body", Column: "body", Type: "TextField", SQLType: "text"},
				{Name: "Published", Column: "published", Type: "BooleanField", SQLType: "boolean", HasDefault: true, Default: false},
				{Name: "Created", Column: "created", Type: "DateTimeField", SQLType: "timestamp with time zone", AutoNowAdd: true},
			},
		},
	})
}
