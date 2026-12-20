package auth

import "github.com/rroblf01/foundry/v3/web"

// URLs returns the standard password reset routes. Mount them under accounts/
// to match the default PasswordResetURL values:
//
//	foundry.Include("accounts/", auth.URLs())
func URLs() *web.Router {
	return web.Patterns(
		web.Path("groups/", GroupListView, "groups"),
		web.Path("groups/add/", GroupChangeView, "group_add"),
		web.Path("groups/<id>/change/", GroupChangeView, "group_change"),
		web.Path("permissions/", PermissionListView, "permissions"),
		web.Path("users/<id>/permissions/", UserPermissionsView, "user_permissions"),
		web.Path("password_change/", LoginRequired(PasswordChangeView), "password_change"),
		web.Path("password_change/done/", LoginRequired(PasswordChangeDoneView), "password_change_done"),
		web.Path("password_reset/", PasswordResetView, "password_reset"),
		web.Path("password_reset/done/", PasswordResetDoneView, "password_reset_done"),
		web.Path("reset/<uid>/<token>/", PasswordResetConfirmView, "password_reset_confirm"),
		web.Path("reset/done/", PasswordResetCompleteView, "password_reset_complete"),
		web.Path("verify-email/<uid>/<token>/", VerifyEmailView, "verify_email"),
	)
}
