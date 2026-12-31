package foundry

import (
	"time"

	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/signing"
	"github.com/rroblf01/foundry/v3/timezone"
	"github.com/rroblf01/foundry/v3/validators"
	"github.com/rroblf01/foundry/v3/web"
)

// Signing, like django.core.signing.
type Signer = signing.Signer

// Signature failures. Test them with errors.Is.
var (
	ErrBadSignature     = signing.ErrBadSignature
	ErrSignatureExpired = signing.ErrExpired
)

// NewSigner returns a signer for one purpose using Settings.SecretKey.
func NewSigner(salt string) *Signer { return signing.New(salt) }

// RandomSecretKey returns a new value for Settings.SecretKey.
func RandomSecretKey() (string, error) { return signing.RandomSecretKey() }

// Validators, like django.core.validators. They are usable in forms
// (forms.Validators) and in models (Meta.Validators).
type (
	// Validator checks one value.
	Validator = validators.Validator
	// ValidatorError is the failure a built-in validator returns.
	ValidatorError = validators.Error
)

var (
	ValidateEmail                  = validators.Email
	ValidateURL                    = validators.URL
	ValidateSlug                   = validators.Slug
	ValidateUnicodeSlug            = validators.UnicodeSlug
	ValidateUUID                   = validators.UUID
	ValidateInteger                = validators.Integer
	ValidateCommaSeparatedIntegers = validators.CommaSeparatedIntegerList
	ValidateIPv4                   = validators.IPv4
	ValidateIPv6                   = validators.IPv6
	ProhibitNullCharacters         = validators.ProhibitNullCharacters
)

// RegexValidator rejects values that do not match pattern.
func RegexValidator(pattern, message string) Validator { return validators.Regex(pattern, message) }

// URLSchemeValidator validates a URL restricted to the schemes.
func URLSchemeValidator(schemes ...string) Validator { return validators.URLWithSchemes(schemes...) }

// MinValueValidator rejects smaller numbers.
func MinValueValidator(limit float64) Validator { return validators.MinValue(limit) }

// MaxValueValidator rejects larger numbers.
func MaxValueValidator(limit float64) Validator { return validators.MaxValue(limit) }

// StepValueValidator accepts multiples of step.
func StepValueValidator(step float64) Validator { return validators.StepValue(step) }

// MinLengthValidator rejects shorter values.
func MinLengthValidator(limit int) Validator { return validators.MinLength(limit) }

// MaxLengthValidator rejects longer values.
func MaxLengthValidator(limit int) Validator { return validators.MaxLength(limit) }

// DecimalValidator limits the digits of a decimal number.
func DecimalValidator(maxDigits, decimalPlaces int) Validator {
	return validators.Decimal(maxDigits, decimalPlaces)
}

// FileExtensionValidator restricts the extension of a file name.
func FileExtensionValidator(allowed ...string) Validator {
	return validators.FileExtension(allowed...)
}

// DateOnly marks a time as a calendar date: templates show it with DATE_FORMAT
// and never move it to another time zone.
func DateOnly(value time.Time) time.Time { return timezone.DateOnly(value) }

// TimeOnly marks a time as a time of day.
func TimeOnly(value time.Time) time.Time { return timezone.TimeOnly(value) }

// View decorators.

// EnsureCSRFCookie makes a view send the CSRF cookie.
func EnsureCSRFCookie(next Handler) Handler { return csrf.EnsureCookie(next) }

// XFrameOptionsDeny forbids framing the view.
func XFrameOptionsDeny(next Handler) Handler { return web.XFrameOptionsDeny(next) }

// XFrameOptionsSameOrigin lets the same site frame the view.
func XFrameOptionsSameOrigin(next Handler) Handler { return web.XFrameOptionsSameOrigin(next) }

// XFrameOptionsExempt lets any page frame the view.
func XFrameOptionsExempt(next Handler) Handler { return web.XFrameOptionsExempt(next) }

// RequireMethods answers 405 to other methods.
func RequireMethods(next Handler, methods ...string) Handler {
	return web.RequireMethods(next, methods...)
}

// RequireGET only admits GET requests.
func RequireGET(next Handler) Handler { return web.RequireGET(next) }

// RequirePOST only admits POST requests.
func RequirePOST(next Handler) Handler { return web.RequirePOST(next) }

// RequireSafe only admits GET and HEAD requests.
func RequireSafe(next Handler) Handler { return web.RequireSafe(next) }

// CacheControl sets the Cache-Control header of the response.
func CacheControl(next Handler, directives ...string) Handler {
	return web.CacheControl(next, directives...)
}

// NeverCache forbids caching of the response.
func NeverCache(next Handler) Handler { return web.NeverCache(next) }

// VaryOnHeaders adds request headers to Vary.
func VaryOnHeaders(next Handler, headers ...string) Handler {
	return web.VaryOnHeaders(next, headers...)
}

// VaryOnCookie marks the response as depending on the Cookie header.
func VaryOnCookie(next Handler) Handler { return web.VaryOnCookie(next) }
