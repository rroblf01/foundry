# SaaS example

A multi-tenant project demonstrating tenant-scoped admin queries and dynamic
changelist columns.

## Run

```sh
go run . migrate
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

Open `/admin/` and create tenants and projects. The admin hook in
`saas/tenant.go` filters projects by the tenant stored in the request context;
`WithTenant` shows how a host/subdomain middleware would populate it.

## Test

```sh
go test ./...
```
