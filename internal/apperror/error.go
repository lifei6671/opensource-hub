package apperror

import "fmt"

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string     { return e.Message }
func Invalid(message string) error { return &Error{400, "invalid_input", message} }
func Conflict() error {
	return &Error{409, "revision_conflict", "内容已变更或标识已被占用，请重新加载"}
}
func NotFound() error                  { return &Error{404, "not_found", "资源不存在"} }
func Forbidden(message string) error   { return &Error{403, "forbidden", message} }
func Unavailable(message string) error { return &Error{503, "unavailable", message} }
func Wrap(err error) error             { return fmt.Errorf("database operation: %w", err) }
