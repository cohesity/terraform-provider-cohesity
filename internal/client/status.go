package client

import (
	"errors"
	"net/http"

	"github.com/go-openapi/runtime"
)

// IsNotFound reports whether err is a go-sdk error response with status 404.
func IsNotFound(err error) bool {
	var coded interface{ Code() int }
	return errors.As(err, &coded) && coded.Code() == http.StatusNotFound
}

// AcceptStatus returns a go-sdk operation option that treats the status the cluster
// actually sends as the one the generated code expects. Some endpoints (for example
// v2 syslog create, get and update) answer 202 where the API specification documents
// 200 or 201, and the generated code reports that as an error.
func AcceptStatus(actual, expected int) func(*runtime.ClientOperation) {
	return func(op *runtime.ClientOperation) {
		inner := op.Reader
		op.Reader = runtime.ClientResponseReaderFunc(func(resp runtime.ClientResponse, consumer runtime.Consumer) (any, error) {
			if resp.Code() == actual {
				resp = statusOverride{ClientResponse: resp, code: expected}
			}
			return inner.ReadResponse(resp, consumer)
		})
	}
}

type statusOverride struct {
	runtime.ClientResponse
	code int
}

func (r statusOverride) Code() int { return r.code }
