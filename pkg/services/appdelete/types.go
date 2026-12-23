package appdelete

import (
	"context"

	"github.com/darksworm/argonaut/pkg/model"
)

type AppDeleteRequest struct {
	AppName           string
	AppNamespace      *string
	Cascade           bool
	PropagationPolicy string
	Force             bool
}

type AppDeleteResponse struct {
	Success bool
	Error   *AppDeleteError
}

type AppDeleteError struct {
	Code       string
	Message    string
	Retryable  bool
	StatusCode int
}

type AppDeleteModalState struct {
	Active          bool
	AppName         string
	AppNamespace    *string
	ConfirmationKey string
	Loading         bool
	Error           *AppDeleteError
	Options         AppDeleteOptions
	ConfirmSelected int
}

type AppDeleteOptions struct {
	Cascade           bool
	PropagationPolicy string
}

func NewAppDeleteModalState() *AppDeleteModalState {
	return &AppDeleteModalState{
		Active:          false,
		ConfirmationKey: "",
		Loading:         false,
		Options: AppDeleteOptions{
			Cascade:           true,
			PropagationPolicy: "foreground",
		},
		ConfirmSelected: 1,
	}
}

type AppDeleteService interface {
	DeleteApplication(ctx context.Context, server *model.Server, req AppDeleteRequest) (*AppDeleteResponse, error)

	ValidateDeleteRequest(req AppDeleteRequest) error
}
