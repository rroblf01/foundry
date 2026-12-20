package api

import (
	"net/http"

	"github.com/rroblf01/foundry/v3/web"
)

// OpenAPIOptions configures the generated document.
type OpenAPIOptions struct {
	Title       string
	Version     string
	Description string
	Servers     []string
}

// OpenAPI returns an OpenAPI 3 document for the registered routes.
func (r *Router) OpenAPI(options OpenAPIOptions) map[string]any {
	if options.Title == "" {
		options.Title = "Foundry API"
	}
	if options.Version == "" {
		options.Version = "1.0.0"
	}
	paths := make(map[string]any, len(r.routes)*2)
	schemas := make(map[string]any, len(r.routes))
	hasAuth := false
	for _, route := range r.routes {
		hasAuth = hasAuth || route.Protected
		schemas[route.Model] = modelSchema(route.Fields)
		path := "/" + route.Path
		collection := map[string]any{
			"get":  listOperation(route),
			"post": createOperation(route),
		}
		detail := map[string]any{
			"get":    retrieveOperation(route),
			"put":    updateOperation(route),
			"patch":  updateOperation(route),
			"delete": deleteOperation(route),
		}
		paths[path+"/"] = collection
		paths[path+"/{id}/"] = detail
	}
	components := map[string]any{"schemas": schemas}
	if hasAuth {
		components["securitySchemes"] = map[string]any{
			"bearerAuth": map[string]any{
				"type":         "http",
				"scheme":       "bearer",
				"bearerFormat": "JWT",
			},
		}
	}
	document := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   options.Title,
			"version": options.Version,
		},
		"paths":      paths,
		"components": components,
	}
	if options.Description != "" {
		document["info"].(map[string]any)["description"] = options.Description
	}
	if len(options.Servers) > 0 {
		servers := make([]map[string]any, len(options.Servers))
		for i, server := range options.Servers {
			servers[i] = map[string]any{"url": server}
		}
		document["servers"] = servers
	}
	return document
}

// OpenAPIHandler serves the generated document as JSON.
func (r *Router) OpenAPIHandler(options OpenAPIOptions) web.Handler {
	document := r.OpenAPI(options)
	return func(w http.ResponseWriter, req *web.Request) {
		writeJSON(w, http.StatusOK, document)
	}
}

func modelSchema(fields []FieldInfo) map[string]any {
	properties := make(map[string]any, len(fields))
	required := make([]string, 0)
	for _, field := range fields {
		kind, format := openapiType(field.Type)
		property := map[string]any{"type": kind}
		if field.Type == "ManyToMany" {
			property["type"] = "array"
			property["items"] = map[string]any{"type": "integer", "format": "int64"}
		} else if format != "" {
			property["format"] = format
		}
		if field.Null {
			property["nullable"] = true
		}
		if field.ReadOnly {
			property["readOnly"] = true
		}
		properties[field.Name] = property
		if field.Required && !field.ReadOnly {
			required = append(required, field.Name)
		}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func openapiType(kind string) (string, string) {
	switch kind {
	case "IntegerField", "BigIntegerField", "SmallIntegerField", "AutoField", "BigAutoField", "PositiveIntegerField", "PositiveSmallIntegerField", "ForeignKey", "OneToOne":
		return "integer", "int64"
	case "FloatField", "DecimalField":
		return "number", ""
	case "BooleanField":
		return "boolean", ""
	case "DateField":
		return "string", "date"
	case "DateTimeField":
		return "string", "date-time"
	case "TimeField":
		return "string", "time"
	case "DurationField":
		return "string", "duration"
	case "JSONField":
		return "object", ""
	case "UUIDField":
		return "string", "uuid"
	case "EmailField":
		return "string", "email"
	case "URLField":
		return "string", "uri"
	case "IPAddressField", "GenericIPAddressField":
		return "string", "ip"
	default:
		return "string", ""
	}
}

func listOperation(route routeInfo) map[string]any {
	parameters := []map[string]any{
		{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1}},
		{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1}},
	}
	if len(route.Search) > 0 {
		parameters = append(parameters, map[string]any{
			"name": "search", "in": "query", "schema": map[string]any{"type": "string"},
		})
	}
	if len(route.Ordering) > 0 {
		parameters = append(parameters, map[string]any{
			"name": "ordering", "in": "query", "schema": map[string]any{"type": "string"},
		})
	}
	for _, filter := range route.Filters {
		parameters = append(parameters, map[string]any{
			"name": filter, "in": "query", "schema": map[string]any{"type": "string"},
		})
	}
	operation := map[string]any{
		"operationId": "list" + route.Model,
		"parameters":  parameters,
		"responses": map[string]any{
			"200": map[string]any{
				"description": "Paginated result",
				"content": map[string]any{
					"application/json": map[string]any{
						"schema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"count":    map[string]any{"type": "integer"},
								"next":     map[string]any{"type": "string", "nullable": true},
								"previous": map[string]any{"type": "string", "nullable": true},
								"results": map[string]any{
									"type":  "array",
									"items": map[string]any{"$ref": "#/components/schemas/" + route.Model},
								},
							},
						},
					},
				},
			},
			"400": errorResponse("Validation error"),
			"401": errorResponse("Unauthorized"),
		},
	}
	addSecurity(operation, route)
	return operation
}

func createOperation(route routeInfo) map[string]any {
	operation := map[string]any{
		"operationId": "create" + route.Model,
		"requestBody": requestBody(route),
		"responses": map[string]any{
			"201": objectResponse(route, "Created"),
			"400": errorResponse("Validation error"),
			"401": errorResponse("Unauthorized"),
		},
	}
	addSecurity(operation, route)
	return operation
}

func retrieveOperation(route routeInfo) map[string]any {
	operation := map[string]any{
		"operationId": "retrieve" + route.Model,
		"parameters":  []map[string]any{idParameter()},
		"responses": map[string]any{
			"200": objectResponse(route, "Object"),
			"401": errorResponse("Unauthorized"),
			"404": errorResponse("Not found"),
		},
	}
	addSecurity(operation, route)
	return operation
}

func updateOperation(route routeInfo) map[string]any {
	operation := map[string]any{
		"operationId": "update" + route.Model,
		"parameters":  []map[string]any{idParameter()},
		"requestBody": requestBody(route),
		"responses": map[string]any{
			"200": objectResponse(route, "Updated object"),
			"400": errorResponse("Validation error"),
			"401": errorResponse("Unauthorized"),
			"404": errorResponse("Not found"),
		},
	}
	addSecurity(operation, route)
	return operation
}

func deleteOperation(route routeInfo) map[string]any {
	operation := map[string]any{
		"operationId": "delete" + route.Model,
		"parameters":  []map[string]any{idParameter()},
		"responses": map[string]any{
			"204": map[string]any{"description": "Deleted"},
			"401": errorResponse("Unauthorized"),
			"404": errorResponse("Not found"),
		},
	}
	addSecurity(operation, route)
	return operation
}

func idParameter() map[string]any {
	return map[string]any{
		"name": "id", "in": "path", "required": true,
		"schema": map[string]any{"type": "string"},
	}
}

func requestBody(route routeInfo) map[string]any {
	return map[string]any{
		"required": true,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/" + route.Model},
			},
		},
	}
}

func objectResponse(route routeInfo, description string) map[string]any {
	return map[string]any{
		"description": description,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/" + route.Model},
			},
		},
	}
}

func errorResponse(description string) map[string]any {
	return map[string]any{
		"description": description,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"detail": map[string]any{"type": "string"}},
				},
			},
		},
	}
}

func addSecurity(operation map[string]any, route routeInfo) {
	if route.Protected {
		operation["security"] = []map[string]any{{"bearerAuth": []string{}}}
	}
}
