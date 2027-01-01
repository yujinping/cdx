package modelgw

import "context"

type InstanceInfo struct {
	ID          InstanceID
	DisplayName string
	AdapterName string
}

type ProviderTarget struct {
	ProviderID string
	BaseURL    string
	EnvKey     string
}

// ManagedProviderSource is the read-only contract consumed by cdx's Codex model
// selection layer. Environment values are passed only to the app-server process.
type ManagedProviderSource interface {
	Instances() []InstanceInfo
	Catalog(context.Context) Catalog
	Target(InstanceID) (ProviderTarget, error)
	Environment() []string
}
