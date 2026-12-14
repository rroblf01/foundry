package saas

import "github.com/rroblf01/foundry/v3"

// Tenant isolates projects for one customer.
type Tenant struct {
	foundry.Model
	Name string `foundry:"CharField,max_length=100"`
	Slug string `foundry:"SlugField,unique"`
}

func (Tenant) Meta() foundry.Meta { return foundry.Meta{TableName: "saas_tenants"} }

// Project belongs to exactly one tenant.
type Project struct {
	foundry.Model
	Tenant foundry.FK[Tenant] `foundry:"ForeignKey,on_delete=CASCADE,related_name=projects"`
	Name   string             `foundry:"CharField,max_length=120"`
	Active bool               `foundry:"BooleanField,default=true"`
}

func (Project) Meta() foundry.Meta { return foundry.Meta{TableName: "saas_projects"} }
