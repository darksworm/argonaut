package api

type ResourceActionRequest struct {
	AppName      string
	AppNamespace *string
	ResourceName string
	Namespace    string
	Kind         string
	Group        string
	Version      string
	Action       string
}
