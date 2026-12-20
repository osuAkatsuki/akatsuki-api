package common

import "io"

// ResponseBase is the data that is always returned with an API request.
type ResponseBase struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

// GetCode retrieves the response code.
func (r ResponseBase) GetCode() int {
	return r.Code
}

// SetCode changes the response code.
func (r *ResponseBase) SetCode(i int) {
	r.Code = i
}

// GetMessage retrieves the response message.
func (r ResponseBase) GetMessage() string {
	return r.Message
}

// CodeMessager is something that has the Code() and Message() methods.
type CodeMessager interface {
	GetMessage() string
	GetCode() int
}

// Refusal is a response that says in a fixed word why something wasn't done, so that the website can
// explain it in the language of its visitor.
type Refusal struct {
	ResponseBase
	Reason string `json:"reason"`
}

// Refuse returns a Refusal. The message is for people who use the API directly.
func Refuse(code int, reason string, message string) CodeMessager {
	return Refusal{ResponseBase{code, message}, reason}
}

// File is a response that isn't JSON. The content is closed after it was sent.
type File struct {
	ResponseBase
	Name        string
	ContentType string
	Content     io.ReadCloser
	Size        int
}

// SimpleResponse returns the most basic response.
func SimpleResponse(code int, message string) CodeMessager {
	return ResponseBase{
		Code:    code,
		Message: message,
	}
}
