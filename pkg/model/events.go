package model

import "time"

type ResourceEvent struct {
	Type     string    `json:"type"`
	Reason   string    `json:"reason"`
	Message  string    `json:"message"`
	Count    int       `json:"count"`
	LastSeen time.Time `json:"lastSeen"`
}

type EventsResource struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
}

type EventsTarget struct {
	AppName      string         `json:"appName"`
	AppNamespace string         `json:"appNamespace"`
	Resource     EventsResource `json:"resource"`
}

type ResourceStatusSummary struct {
	Health        string    `json:"health"`
	Sync          string    `json:"sync"`
	HealthMessage string    `json:"healthMessage"`
	CreatedAt     time.Time `json:"createdAt"`
}

type EventsState struct {
	Target         EventsTarget           `json:"target"`
	Items          []ResourceEvent        `json:"items"`
	Offset         int                    `json:"offset"`
	Loading        bool                   `json:"loading"`
	Error          string                 `json:"error"`
	Notice         string                 `json:"notice,omitempty"`
	ResourceStatus *ResourceStatusSummary `json:"resourceStatus,omitempty"`
	Details        *SyncStatusDetails     `json:"details,omitempty"`
	DetailsLoading bool                   `json:"detailsLoading,omitempty"`
	DetailsError   string                 `json:"detailsError,omitempty"`
	LastRefreshed  time.Time              `json:"-"`
	LoadSeq        int                    `json:"-"`
}

type SyncStatusTarget struct {
	AppName      string `json:"appName"`
	AppNamespace string `json:"appNamespace"`
}
