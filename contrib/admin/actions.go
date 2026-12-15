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

// ActionsFor returns the changelist actions for ctx. A nil result from
// GetActions falls back to Options.Actions.
func (admin *ModelAdmin) ActionsFor(ctx context.Context) []Action {
	if admin.Options.GetActions != nil {
		if actions := admin.Options.GetActions(ctx); actions != nil {
			return actions
		}
	}
	return admin.Options.Actions
}

// ActionFor finds a changelist action by name for ctx. GetAction is consulted
// first when set; otherwise (or when it reports no match) ActionsFor is
// searched.
func (admin *ModelAdmin) ActionFor(ctx context.Context, name string) (Action, bool) {
	if admin.Options.GetAction != nil {
		if action, ok := admin.Options.GetAction(ctx, name); ok {
			return action, true
		}
	}
	for _, action := range admin.ActionsFor(ctx) {
		if action.Name == name {
			return action, true
		}
	}
	return Action{}, false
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
