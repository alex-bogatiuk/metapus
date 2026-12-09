package apperror

import "net/http"

// PublicRowError returns the code and message safe to display in an import
// diagnostic. Only public client errors may be shown.
func PublicRowError(err error) (*AppError, bool) {
	app, ok := AsAppError(err)
	if !ok || app == nil || app.HTTPStatus < http.StatusBadRequest || app.HTTPStatus >= http.StatusInternalServerError ||
		app.Code == CodeInternal || app.Code == CodeDatabase {
		return nil, false
	}
	return app, true
}
