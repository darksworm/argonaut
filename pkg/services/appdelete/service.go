package appdelete

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type ApplicationAPI interface {
	DeleteApplication(ctx context.Context, req api.DeleteRequest) error
}

type appDeleteServiceImpl struct {
	appService ApplicationAPI
}

func NewAppDeleteService(server *model.Server) AppDeleteService {
	return &appDeleteServiceImpl{
		appService: api.NewApplicationService(server),
	}
}

func NewAppDeleteServiceWithAPI(appService ApplicationAPI) AppDeleteService {
	return &appDeleteServiceImpl{
		appService: appService,
	}
}

func (s *appDeleteServiceImpl) DeleteApplication(ctx context.Context, server *model.Server, req AppDeleteRequest) (*AppDeleteResponse, error) {
	if err := s.ValidateDeleteRequest(req); err != nil {
		return nil, err
	}

	apiReq := toAPIDeleteRequest(req)

	err := s.appService.DeleteApplication(ctx, apiReq)
	if err != nil {
		deleteErr := s.handleAPIError(err)
		return &AppDeleteResponse{
			Success: false,
			Error:   deleteErr,
		}, nil
	}

	return &AppDeleteResponse{
		Success: true,
		Error:   nil,
	}, nil
}

func toAPIDeleteRequest(req AppDeleteRequest) api.DeleteRequest {
	return api.DeleteRequest{
		AppName:           req.AppName,
		AppNamespace:      req.AppNamespace,
		Cascade:           req.Cascade,
		PropagationPolicy: req.PropagationPolicy,
	}
}

func (s *appDeleteServiceImpl) ValidateDeleteRequest(req AppDeleteRequest) error {
	if req.AppName == "" {
		return fmt.Errorf("application name is required")
	}

	if req.PropagationPolicy != "" && !isValidPropagationPolicy(req.PropagationPolicy) {
		return fmt.Errorf("invalid propagation policy")
	}

	return nil
}

func isValidPropagationPolicy(propagationPolicy string) bool {
	validPolicies := []string{"foreground", "background", "orphan"}
	for _, policy := range validPolicies {
		if propagationPolicy == policy {
			return true
		}
	}
	return false
}

func (s *appDeleteServiceImpl) handleAPIError(err error) *AppDeleteError {
	errStr := err.Error()

	if known := knownDeleteError(errStr); known != nil {
		return known
	}

	return &AppDeleteError{
		Code:       "UNKNOWN",
		Message:    err.Error(),
		Retryable:  true,
		StatusCode: statusCodeFromText(errStr),
	}
}

var knownDeleteErrors = []struct {
	markers   []string
	deleteErr AppDeleteError
}{
	{[]string{"404"}, AppDeleteError{
		Code: "NOT_FOUND", Message: "Application no longer exists", Retryable: false, StatusCode: 404,
	}},
	{[]string{"403", "Forbidden"}, AppDeleteError{
		Code: "FORBIDDEN", Message: "Permission denied to delete application", Retryable: false, StatusCode: 403,
	}},
	{[]string{"409", "Conflict"}, AppDeleteError{
		Code: "CONFLICT", Message: "Application has finalizers or cannot be deleted", Retryable: true, StatusCode: 409,
	}},
	{[]string{"500", "Internal Server Error"}, AppDeleteError{
		Code: "SERVER_ERROR", Message: "Server error occurred during deletion", Retryable: true, StatusCode: 500,
	}},
}

func knownDeleteError(errStr string) *AppDeleteError {
	for _, known := range knownDeleteErrors {
		if containsAnyMarker(errStr, known.markers) {
			deleteErr := known.deleteErr
			return &deleteErr
		}
	}
	return nil
}

func containsAnyMarker(errStr string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(errStr, marker) {
			return true
		}
	}
	return false
}

func statusCodeFromText(errStr string) int {
	parts := strings.Fields(errStr)
	for _, part := range parts {
		if code, err := strconv.Atoi(part); err == nil && code >= 400 && code < 600 {
			return code
		}
	}
	return 0
}

func (s *appDeleteServiceImpl) removeAppFromList(apps []model.App, appName string) []model.App {
	result := make([]model.App, 0, len(apps))
	for _, app := range apps {
		if app.Name != appName {
			result = append(result, app)
		}
	}
	return result
}
