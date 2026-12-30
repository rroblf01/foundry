package auth

import (
	"context"
	"sync"
)

// ObjectPermissionChecker decides whether user may perform codename on a
// specific object. Returning false lets the next checker decide; returning an
// error denies access.
type ObjectPermissionChecker interface {
	HasObjectPermission(ctx context.Context, user *User, codename string, object any) (bool, error)
}

// ObjectPermissionFunc adapts a function to ObjectPermissionChecker.
type ObjectPermissionFunc func(ctx context.Context, user *User, codename string, object any) (bool, error)

// HasObjectPermission implements ObjectPermissionChecker.
func (f ObjectPermissionFunc) HasObjectPermission(ctx context.Context, user *User, codename string, object any) (bool, error) {
	return f(ctx, user, codename, object)
}

var (
	objectPermissionMu       sync.RWMutex
	objectPermissionCheckers []ObjectPermissionChecker
)

// RegisterObjectPermission appends a checker. Checkers run in registration
// order and the first true result allows the action.
func RegisterObjectPermission(checker ObjectPermissionChecker) {
	if checker == nil {
		return
	}
	objectPermissionMu.Lock()
	objectPermissionCheckers = append(objectPermissionCheckers, checker)
	objectPermissionMu.Unlock()
}

// ResetObjectPermissions removes every checker. It is intended for tests.
func ResetObjectPermissions() {
	objectPermissionMu.Lock()
	objectPermissionCheckers = nil
	objectPermissionMu.Unlock()
}

// HasObjectPermission checks a permission against an object. Superusers
// always pass. Without registered checkers it falls back to the global
// permission.
func HasObjectPermission(ctx context.Context, user *User, codename string, object any) bool {
	if user == nil || !user.IsActive {
		return false
	}
	if user.IsSuperuser {
		return true
	}
	objectPermissionMu.RLock()
	checkers := append([]ObjectPermissionChecker(nil), objectPermissionCheckers...)
	objectPermissionMu.RUnlock()
	if len(checkers) == 0 {
		return HasPermission(user, ctx, codename)
	}
	for _, checker := range checkers {
		allowed, err := checker.HasObjectPermission(ctx, user, codename, object)
		if err != nil {
			return false
		}
		if allowed {
			return true
		}
	}
	return false
}

// HasObjectPerm is the method form of HasObjectPermission.
func (u *User) HasObjectPerm(ctx context.Context, codename string, object any) bool {
	return HasObjectPermission(ctx, u, codename, object)
}
