package main

type ResourceIdentifier struct {
	AppName      string
	AppNamespace *string
	Group        string
	Kind         string
	Namespace    string
	Name         string
}

type TLSConfig struct {
	CACertFile     string
	CACertDir      string
	ClientCertFile string
	ClientKeyFile  string
}

type DeleteOptions struct {
	Cascade           bool
	PropagationPolicy string
	Force             bool
}

type AppDeleteParams struct {
	AppName   string
	Namespace *string
	Options   DeleteOptions
}
