package domain

import "strings"

// ScopePublish is the agent and deploy-token scope that may publish; ScopeRead (access.go) reads.
const ScopePublish = "publish"

// AgentScope is the effective scope of an agent grant: publish when the grant includes it, read
// otherwise.
func AgentScope(granted string) string {
	for _, s := range strings.Fields(granted) {
		if s == ScopePublish {
			return ScopePublish
		}
	}
	return ScopeRead
}
