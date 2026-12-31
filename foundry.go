package foundry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// Public aliases. They let application code use a single import path while the
// implementation stays split into focused packages.
type (
	// Settings is the project configuration, the counterpart of Django's
	// settings module.
	Settings = conf.Settings

	// Database describes a single database connection.
	Database = conf.Database

	// TemplateDir points the template engine at a directory.
	TemplateDir = conf.TemplateDir

	// Middleware wraps an http.Handler.
	Middleware = conf.Middleware

	// MiddlewareFunc adapts a function to the Middleware interface.
	MiddlewareFunc = conf.MiddlewareFunc

	// Hooks adapts Django-style request/response/exception hooks.
	Hooks = web.Hooks

	// HookResponse is a buffered response for Hooks.
	HookResponse = web.HookResponse

	// AppConfig describes an installed application.
	AppConfig = apps.Config

	// ValidationError collects validation failures, optionally by field.
	ValidationError = errs.ValidationError

	// Model is embedded in every Foundry model and provides the automatic
	// primary key plus the Save, Delete and RefreshFromDB helpers.
	Model = orm.Model

	// Meta customises a model's table, ordering and labels.
	Meta = orm.Meta

	// Index declares a database index in Meta.Indexes.
	Index = orm.Index

	// Constraint declares a check, unique or foreign key constraint in
	// Meta.Constraints.
	Constraint = orm.Constraint

	// QuerySet is a lazy query over a model.
	QuerySet[T any] = orm.QuerySet[T]

	// QExpr is a composable filter tree.
	QExpr = orm.QExpr

	// FRef references a column by name.
	FRef = orm.FRef

	// FExpr is an arithmetic expression over an FRef.
	FExpr = orm.FExpr

	// Agg is an aggregate expression such as SUM(age).
	Agg = orm.Agg

	// D is a template context.
	D = templates.D

	// Template is a compiled template.
	Template = templates.Template

	// Request is an HTTP request with router parameters.
	Request = web.Request

	// Handler is the signature of a Foundry view.
	Handler = web.Handler

	// Router dispatches URLs to views.
	Router = web.Router

	// Route is one URL pattern.
	Route = web.Route

	// FK is a foreign key to another model.
	FK[T any] = orm.FK[T]

	// M2M is a many-to-many relation managed through a join table.
	M2M[T any] = orm.M2M[T]

	// Drain coordinates graceful shutdown and streaming handler shutdown.
	Drain = web.Drain

	// QueryEvent describes one database operation or connection event.
	QueryEvent = db.QueryEvent

	// QueryObserver receives database query and connection lifecycle events.
	QueryObserver = db.Observer
)

// SetQueryObserver installs a process-wide database observer and returns a
// restore function. It is disabled by default.
func SetQueryObserver(observer QueryObserver) func() {
	return orm.SetQueryObserver(observer)
}

// NewDrain returns a graceful drain controller.
func NewDrain() *Drain { return web.NewDrain() }

// ReadinessHandlerWithDrain reports 503 while drain is shutting down and
// otherwise runs the named dependency checks like ReadinessHandler.
func ReadinessHandlerWithDrain(checks map[string]func(context.Context) error, drain *Drain) http.Handler {
	base := ReadinessHandler(checks)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if drain != nil && drain.Draining() {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "draining"})
			return
		}
		base.ServeHTTP(w, r)
	})
}

// Database engines and connection defaults.
const (
	// EnginePostgres selects the built-in PostgreSQL driver.
	EnginePostgres = conf.EnginePostgres

	// EngineSQLite selects the built-in SQLite engine.
	EngineSQLite = conf.EngineSQLite

	// EngineMySQL selects the built-in MySQL/MariaDB engine.
	EngineMySQL = conf.EngineMySQL

	// DefaultPostgresPort is used when Database.Port is zero.
	DefaultPostgresPort = conf.DefaultPostgresPort
)

// Sentinel errors. Test them with errors.Is.
var (
	// ErrDoesNotExist reports that a query matched no rows.
	ErrDoesNotExist = errs.ErrDoesNotExist

	// ErrMultipleObjects reports that a query expected a single row and
	// matched more than one.
	ErrMultipleObjects = errs.ErrMultipleObjects

	// ErrImproperlyConfigured reports missing or invalid configuration.
	ErrImproperlyConfigured = errs.ErrImproperlyConfigured

	// ErrSuspiciousOperation reports a request that failed a security check.
	ErrSuspiciousOperation = errs.ErrSuspiciousOperation

	// ErrPermissionDenied reports that the current user is not allowed to
	// perform the operation.
	ErrPermissionDenied = errs.ErrPermissionDenied

	// ErrValidationFailed is matched by every *ValidationError.
	ErrValidationFailed = errs.ErrValidationFailed

	// ErrIntegrity reports a database constraint violation.
	ErrIntegrity = errs.ErrIntegrity

	// ErrNotSupported reports an operation the backend cannot perform.
	ErrNotSupported = errs.ErrNotSupported

	// ErrOverloaded reports temporary capacity exhaustion; mapped to HTTP 503.
	ErrOverloaded = errs.ErrOverloaded
)

// NewValidationError returns a *ValidationError with one non-field message.
// NewHookResponse returns an empty buffered hook response.
func NewHookResponse() *HookResponse { return web.NewHookResponse() }

func NewValidationError(format string, args ...any) *ValidationError {
	return errs.NewValidationError(format, args...)
}

// NewFieldError returns a *ValidationError attached to a single field.
func NewFieldError(field, format string, args ...any) *ValidationError {
	return errs.NewFieldError(field, format, args...)
}

// ImproperlyConfigured returns an error wrapping ErrImproperlyConfigured.
func ImproperlyConfigured(format string, args ...any) error {
	return errs.ImproperlyConfigured(format, args...)
}

// RegisterApp registers an installed application. It is normally called from
// an init function in the application's apps.go file.
func RegisterApp(c AppConfig) {
	apps.MustRegister(c)
}

// Register compiles the metadata of a model and adds it to the global
// registry. Call it from an init function.
func Register[T any]() {
	orm.Register[T]()
}

// TryRegister is Register without the panic.
func TryRegister[T any]() error {
	return orm.TryRegister[T]()
}

// Objects returns the base queryset of a model.
func Objects[T any]() *QuerySet[T] {
	return orm.Objects[T]()
}

// Create inserts a model and fills in the generated primary key.
func Create[T any](ctx context.Context, model *T) error {
	return orm.Create(ctx, model)
}

// Save inserts or updates a model.
func Save[T any](ctx context.Context, model *T) error {
	return orm.Save(ctx, model)
}

// Delete removes a model row by primary key.
func Delete[T any](ctx context.Context, model *T) error {
	return orm.Delete(ctx, model)
}

// Q builds a composable filter tree.
func Q(pairs ...any) *QExpr {
	return orm.Q(pairs...)
}

// F references a column by name inside update expressions.
func F(name string) *FRef {
	return orm.F(name)
}

// Atomic runs fn inside a database transaction, using savepoints when nested.
func Atomic(ctx context.Context, fn func(ctx context.Context) error) error {
	return orm.Atomic(ctx, fn)
}

// AtomicOn runs fn inside a transaction on a specific database alias.
func AtomicOn(ctx context.Context, alias string, fn func(context.Context) error) error {
	return orm.AtomicOn(ctx, alias, fn)
}

// AtomicWrite starts a transaction on the write alias routed for model.
func AtomicWrite(ctx context.Context, model string, fn func(context.Context) error) error {
	return orm.AtomicWrite(ctx, model, fn)
}

// OnCommit runs fn once the outermost Atomic block commits, immediately when
// there is no transaction.
func OnCommit(ctx context.Context, fn func()) { orm.OnCommit(ctx, fn) }

// InAtomic reports whether the context carries an active transaction.
func InAtomic(ctx context.Context) bool {
	return orm.InAtomic(ctx)
}

// BulkOptions tunes BulkCreate (batch size, ignored or updated conflicts).
type BulkOptions = orm.BulkOptions

// BulkCreate inserts many models in as few statements as possible.
func BulkCreate[T any](ctx context.Context, models []T, options ...BulkOptions) error {
	return orm.BulkCreate(ctx, models, options...)
}

// GetOrCreate returns the matching object or creates it from defaults.
func GetOrCreate[T any](ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	return orm.GetOrCreate[T](ctx, defaults, pairs...)
}

// UpdateOrCreate returns the matching object after applying defaults, creating
// it when needed.
func UpdateOrCreate[T any](ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	return orm.UpdateOrCreate[T](ctx, defaults, pairs...)
}

// BulkUpdate updates the given fields of every model.
func BulkUpdate[T any](ctx context.Context, models []T, fields ...string) error {
	return orm.BulkUpdate(ctx, models, fields...)
}

// Sum builds SUM(field).
func Sum(field string) Agg { return orm.Sum(field) }

// Avg builds AVG(field).
func Avg(field string) Agg { return orm.Avg(field) }

// Min builds MIN(field).
func Min(field string) Agg { return orm.Min(field) }

// Max builds MAX(field).
func Max(field string) Agg { return orm.Max(field) }

// CountDistinct builds COUNT(DISTINCT field).
func CountDistinct(field string) Agg { return orm.CountDistinct(field) }

// Count builds COUNT(field); an empty field means COUNT(*).
func Count(field string) Agg { return orm.CountAgg(field) }

// Raw runs a SQL query and scans the rows into T by column name.
func Raw[T any](ctx context.Context, sql string, args ...any) ([]T, error) {
	return orm.Raw[T](ctx, sql, args...)
}

// RawExec runs a SQL statement without scanning rows.
func RawExec(ctx context.Context, sql string, args ...any) (db.Result, error) {
	return orm.RawExec(ctx, sql, args...)
}

// Path declares a URL route. Converters use <int:id>, <slug:x>, <uuid:x>,
// <path:x> and <str:x>.
func Path(pattern string, handler Handler, name ...string) *Route {
	return web.Path(pattern, handler, name...)
}

// Patterns builds a router, panicking on invalid patterns.
func Patterns(patterns ...web.Pattern) *Router {
	return web.Patterns(patterns...)
}

// FileResponse serves content inline or as a download, with range support.
func FileResponse(w http.ResponseWriter, r *web.Request, name string, content io.ReadSeeker, asAttachment bool) {
	web.FileResponse(w, r, name, content, asAttachment)
}

// SetSignedCookie stores a cookie whose value is signed; read it with
// Request.SignedCookie.
func SetSignedCookie(w http.ResponseWriter, cookie http.Cookie, salt string) error {
	return web.SetSignedCookie(w, cookie, salt)
}

// Include mounts patterns under a URL prefix.
func Include(prefix string, patterns ...web.Pattern) *Router {
	return web.Include(prefix, patterns...)
}

// Language is one entry of Settings.Languages.
type Language = conf.Language

// LazyURL is an address resolved when it is used.
type LazyURL = web.LazyURL

// RePath declares a route from a regular expression, like Django's re_path.
func RePath(expression string, handler Handler, name ...string) *Route {
	return web.RePath(expression, handler, name...)
}

// I18nPatterns serves patterns under a language prefix, like i18n_patterns.
func I18nPatterns(patterns ...web.Pattern) *Router {
	return web.I18nPatterns(patterns...)
}

// Reverse builds a URL from a route name with the default router.
func Reverse(name string, args ...any) (string, error) { return web.Reverse(name, args...) }

// ReverseLazy is Reverse deferred until the URL is used.
func ReverseLazy(name string, args ...any) LazyURL { return web.ReverseLazy(name, args...) }

// SetDefaultRouter names the router of Reverse when Settings.RootHandler is
// not a *Router.
func SetDefaultRouter(router *Router) { web.SetDefaultRouter(router) }

// SetLanguage is Django's set_language view.
func SetLanguage(w http.ResponseWriter, r *Request) { web.SetLanguage(w, r) }

// Kwargs passes arguments to Reverse by name.
type Kwargs = web.Kwargs

// RegisterConverter adds a path converter, like Django's register_converter.
func RegisterConverter(kind, pattern string) error {
	return web.RegisterConverter(kind, pattern)
}

// Configure validates the settings and installs them as the active
// configuration. Main and Execute call it automatically.
func Configure(s Settings) error {
	if err := conf.Configure(s); err != nil {
		return err
	}
	configureMedia(conf.Get())
	return i18n.LoadConfiguredCatalogs()
}

// configureMedia points the default storage at Settings.MediaRoot.
func configureMedia(settings *conf.Settings) {
	if settings.MediaRoot != "" {
		files.DefaultStorage = files.NewFileSystemStorage(settings.MediaRoot, settings.MediaURL)
	}
}

// IO groups the standard streams used by Main.
type IO struct {
	// In is the standard input. Management commands such as shell read from
	// it.
	In io.Reader

	// Out and Err are the standard output and error streams.
	Out io.Writer
	Err io.Writer
}

// Main validates the settings and dispatches a management command. It is the
// testable counterpart of Execute and returns a process exit code.
func Main(ctx context.Context, s Settings, args []string, stdio IO) int {
	if stdio.Out == nil {
		stdio.Out = io.Discard
	}
	if stdio.Err == nil {
		stdio.Err = io.Discard
	}
	if err := conf.Configure(s); err != nil {
		fmt.Fprintf(stdio.Err, "foundry: %v\n", err)
		return 1
	}
	configureMedia(conf.Get())
	if err := i18n.LoadConfiguredCatalogs(); err != nil {
		fmt.Fprintf(stdio.Err, "foundry: %v\n", err)
		return 1
	}
	env := &cli.Env{
		Settings: conf.Get(),
		In:       stdio.In,
		Out:      stdio.Out,
		Err:      stdio.Err,
	}
	return cli.Main(ctx, env, args)
}

// Execute is the entry point of a Foundry project. It parses os.Args, runs the
// requested management command and exits the process when the command fails.
//
// A project's main.go is just:
//
//	func main() {
//		foundry.Execute(settings.Settings)
//	}
func Execute(s Settings) {
	code := Main(context.Background(), s, os.Args[1:], IO{
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	})
	if code != 0 {
		os.Exit(code)
	}
}

// AggregateOf aggregates over a relation, for QuerySet.Alias.
func AggregateOf(relation string, aggregate Agg) orm.Expr {
	return orm.AggregateOf(relation, aggregate)
}

// Annotated is a model with the values of the queryset's aliases.
type Annotated[T any] = orm.Annotated[T]

// Prefetch loads a relation with its own queryset into the field toAttr.
func Prefetch[R any](relation string, queryset *QuerySet[R], toAttr string) orm.PrefetchSpec {
	return orm.Prefetch(relation, queryset, toAttr)
}

// Exists is a condition that holds when the queryset returns a row.
func Exists[T any](queryset *QuerySet[T]) *QExpr { return orm.Exists(queryset) }

// FullClean validates a model like Django's full_clean.
func FullClean(ctx context.Context, model any) error { return orm.FullClean(ctx, model) }

// Display returns the label of a field's current choice.
func Display(model any, field string) string { return orm.Display(model, field) }

// LoadRelated loads the object referenced by the composite foreign key
// accessor of instance.
func LoadRelated[T any](ctx context.Context, instance any, accessor string) (*T, error) {
	return orm.LoadRelated[T](ctx, instance, accessor)
}
