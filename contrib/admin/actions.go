package admin

import "context"

// ActionOption customises an action created by ActionFunc.
type ActionOption func(*Action)

// ActionRequiresConfirmation shows the confirmation page before running.
func ActionRequiresConfirmation() ActionOption {
	return func(action *Action) { action.RequiresConfirmation = true }
}

// ActionPermission sets the codename required to run the action.
func ActionPermission(codename string) ActionOption {
	return func(action *Action) { action.Permission = codename }
}

// ActionLog sets the history action and message.
func ActionLog(logAction, message string) ActionOption {
	return func(action *Action) {
		action.LogAction = logAction
		action.LogMessage = message
	}
}

// ActionBatchSize splits large selections into batches.
func ActionBatchSize(size int) ActionOption {
	return func(action *Action) { action.BatchSize = size }
}

// ActionFunc builds a bulk action without constructing the struct by hand.
func ActionFunc(name, label string, run func(context.Context, []int64) error, options ...ActionOption) Action {
	action := Action{Name: name, Label: label, Run: run}
	for _, option := range options {
		if option != nil {
			option(&action)
		}
	}
	return action
}
