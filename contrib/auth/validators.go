package auth

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rroblf01/foundry/v2/errs"
)

// PasswordValidator checks a candidate password. Return a *errs.ValidationError
// with user-facing messages when the password is unacceptable.
type PasswordValidator interface {
	Validate(password string, user *User) error
}

// PasswordValidators is the ordered list used by ValidatePassword. When it is
// empty, DefaultPasswordValidators is used.
var PasswordValidators []PasswordValidator

// DefaultPasswordValidators mirrors Django's default AUTH_PASSWORD_VALIDATORS.
func DefaultPasswordValidators() []PasswordValidator {
	return []PasswordValidator{
		MinimumLengthValidator{Length: 8},
		CommonPasswordValidator{},
		NumericPasswordValidator{},
		UserAttributeSimilarityValidator{},
	}
}

// ValidatePassword checks password against PasswordValidators (or the defaults
// when that list is empty).
func ValidatePassword(password string, user *User) error {
	validators := PasswordValidators
	if len(validators) == 0 {
		validators = DefaultPasswordValidators()
	}
	return ValidatePasswordWith(password, user, validators...)
}

// ValidatePasswordWith checks password against the given validators and merges
// every failure into one ValidationError.
func ValidatePasswordWith(password string, user *User, validators ...PasswordValidator) error {
	validation := &errs.ValidationError{}
	for _, validator := range validators {
		if validator == nil {
			continue
		}
		err := validator.Validate(password, user)
		if err == nil {
			continue
		}
		var fieldError *errs.ValidationError
		if errors.As(err, &fieldError) {
			validation.Merge(fieldError)
			continue
		}
		validation.Add("", "%s", err)
	}
	if validation.Empty() {
		return nil
	}
	return validation
}

// MinimumLengthValidator rejects passwords shorter than Length characters.
type MinimumLengthValidator struct {
	Length int
}

// Validate implements PasswordValidator.
func (v MinimumLengthValidator) Validate(password string, _ *User) error {
	limit := v.Length
	if limit <= 0 {
		limit = 8
	}
	if utf8.RuneCountInString(password) < limit {
		return errs.NewValidationError(
			"This password is too short. It must contain at least %d characters.", limit)
	}
	return nil
}

// NumericPasswordValidator rejects passwords made only of digits.
type NumericPasswordValidator struct{}

// Validate implements PasswordValidator.
func (NumericPasswordValidator) Validate(password string, _ *User) error {
	if password == "" {
		return nil
	}
	for _, r := range password {
		if !unicode.IsDigit(r) {
			return nil
		}
	}
	return errs.NewValidationError("This password is entirely numeric.")
}

// CommonPasswordValidator rejects well-known passwords. Passwords is compared
// case-insensitively; a nil list uses DefaultCommonPasswords.
type CommonPasswordValidator struct {
	Passwords []string
}

// Validate implements PasswordValidator.
func (v CommonPasswordValidator) Validate(password string, _ *User) error {
	passwords := v.Passwords
	if len(passwords) == 0 {
		passwords = DefaultCommonPasswords
	}
	lower := strings.ToLower(password)
	for _, common := range passwords {
		if lower == strings.ToLower(common) {
			return errs.NewValidationError("This password is too common.")
		}
	}
	return nil
}

// DefaultCommonPasswords is a compact list of the most frequently used
// passwords. It is intentionally a subset of Django's list.
var DefaultCommonPasswords = []string{
	"123456", "123456789", "12345678", "12345", "1234567", "password", "qwerty",
	"abc123", "111111", "123123", "admin", "letmein", "welcome", "monkey",
	"dragon", "football", "iloveyou", "master", "sunshine", "princess",
	"trustno1", "passw0rd", "shadow", "superman", "michael", "qwerty123",
	"password1", "password123", "1q2w3e4r", "654321", "000000", "computer",
	"charlie", "aa123456", "donald", "qwertyuiop", "zaq12wsx", "freedom",
}

// UserAttributeSimilarityValidator rejects passwords similar to the user's
// username, name or email. MaxSimilarity defaults to 0.7.
type UserAttributeSimilarityValidator struct {
	MaxSimilarity float64
	Attributes    []string
}

// Validate implements PasswordValidator.
func (v UserAttributeSimilarityValidator) Validate(password string, user *User) error {
	if user == nil || password == "" {
		return nil
	}
	threshold := v.MaxSimilarity
	if threshold <= 0 {
		threshold = 0.7
	}
	attributes := v.Attributes
	if len(attributes) == 0 {
		attributes = []string{"username", "first_name", "last_name", "email"}
	}
	for _, attribute := range attributes {
		value := userAttribute(user, attribute)
		if len(value) < 3 {
			continue
		}
		if passwordSimilarity(password, value) >= threshold {
			return errs.NewValidationError("The password is too similar to the %s.",
				strings.ReplaceAll(attribute, "_", " "))
		}
	}
	return nil
}

func userAttribute(user *User, attribute string) string {
	switch strings.ToLower(attribute) {
	case "username":
		return user.Username
	case "first_name", "firstname":
		return user.FirstName
	case "last_name", "lastname":
		return user.LastName
	case "email":
		return user.Email
	case "full_name", "fullname":
		return strings.TrimSpace(user.FirstName + " " + user.LastName)
	}
	return ""
}

// passwordSimilarity returns a 0..1 similarity based on the normalized
// Levenshtein distance. A password containing the attribute (or vice versa)
// counts as a full match.
func passwordSimilarity(password, attribute string) float64 {
	left := strings.ToLower(strings.TrimSpace(password))
	right := strings.ToLower(strings.TrimSpace(attribute))
	if left == "" || right == "" {
		return 0
	}
	if strings.Contains(left, right) || strings.Contains(right, left) {
		return 1
	}
	distance := levenshtein(left, right)
	longest := len(left)
	if len(right) > longest {
		longest = len(right)
	}
	if longest == 0 {
		return 0
	}
	return 1 - float64(distance)/float64(longest)
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	previous := make([]int, len(br)+1)
	current := make([]int, len(br)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		current[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			current[j] = minInt(
				current[j-1]+1,
				minInt(previous[j]+1, previous[j-1]+cost),
			)
		}
		previous, current = current, previous
	}
	return previous[len(br)]
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// SetPasswordValidated validates the password and stores its hash.
func (u *User) SetPasswordValidated(password string) error {
	if err := ValidatePassword(password, u); err != nil {
		return err
	}
	return u.SetPassword(password)
}

// String returns a human readable validator description.
func (v MinimumLengthValidator) String() string {
	limit := v.Length
	if limit <= 0 {
		limit = 8
	}
	return fmt.Sprintf("MinimumLengthValidator(%d)", limit)
}
