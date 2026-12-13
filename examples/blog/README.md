# blog

A Foundry project generated with `foundry startproject`.

## Quick start

```sh
go run . check
go run . migrate
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

Open http://127.0.0.1:8000/ for the blog, http://127.0.0.1:8000/admin/ for the admin and http://127.0.0.1:8000/blog/ for the sample application.

## Layout

```
main.go       management entry point (like manage.py)
settings.go   configuration
urls.go       root URL patterns
blog/         sample application (models, views, admin, migrations)
templates/    project templates
```

## Development

```sh
go run . makemigrations
go run . migrate
go run . shell
go run . showmigrations
```
