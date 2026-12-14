# Custom admin example

An independent `AdminSite` mounted at `/ops/` with a theme, logo/favicon,
sensitive-field masking, field overrides, a per-field form hook and a dry-run
action.

## Run

```sh
go run . migrate
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

Open http://127.0.0.1:8000/ops/ . The **Internal** field is masked in the
changelist and history; the **Publish selected** action exposes a **Dry run**
button before mutating data.

## Test

```sh
go test ./...
```
