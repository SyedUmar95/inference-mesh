package model

type Capability string

const (
	CapabilityChat      Capability = "chat"
	CapabilityStreaming Capability = "streaming"
)

type Definition struct {
	ID              string
	ProviderName    string
	ProviderModelID string
	Capabilities    []Capability
	Enabled         bool
}
