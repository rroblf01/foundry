package forms

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/rroblf01/foundry/v3/validators"
)

// ErrorMessages replaces a field's messages by code, like Django's
// error_messages. The codes are "required", "invalid", "invalid_choice",
// "max_length", "min_length", "incomplete", "file_too_large",
// "invalid_extension", "invalid_image", "invalid_dimensions" and those of the
// validators ("min_value", "max_value", ...). A message may keep the %d of the
// one it replaces.
func ErrorMessages(messages map[string]string) Option {
	return func(f *Field) {
		if f.ErrorMessages == nil {
			f.ErrorMessages = make(map[string]string, len(messages))
		}
		maps.Copy(f.ErrorMessages, messages)
	}
}

var messageCodes = map[string]string{
	"This field is required.":                                                 "required",
	"Enter a complete value.":                                                 "incomplete",
	"Ensure this value has at least %d characters.":                           "min_length",
	"Ensure this value has at most %d characters.":                            "max_length",
	"Select a valid choice.":                                                  "invalid_choice",
	"Select a valid choice. That choice is not one of the available choices.": "invalid_choice",
	"File is too large.":                                                      "file_too_large",
	"File type is not allowed.":                                               "invalid_extension",
	"Image dimensions are not allowed.":                                       "invalid_dimensions",
	"Upload a valid image. The file you uploaded was either not an image or a corrupted image.": "invalid_image",
}

// message is the field's text for a built-in message.
func (f *Field) message(ctx context.Context, msgid string, args ...any) string {
	code, ok := messageCodes[msgid]
	if !ok {
		code = "invalid"
	}
	return f.format(ctx, code, msgid, args)
}

func (f *Field) format(ctx context.Context, code, msgid string, args []any) string {
	if custom, ok := f.ErrorMessages[code]; ok {
		msgid = custom
		if !strings.Contains(custom, "%") {
			args = nil
		}
	}
	text := translate(ctx, msgid)
	if len(args) > 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

// validatorMessage is the field's text for the error of a validator.
func (f *Field) validatorMessage(ctx context.Context, err error) string {
	var failure *validators.Error
	if errors.As(err, &failure) {
		return f.format(ctx, failure.Code, failure.Message, failure.Args)
	}
	if code, ok := messageCodes[err.Error()]; ok {
		return f.format(ctx, code, err.Error(), nil)
	}
	return errorMessage(ctx, err)
}
