package client

import (
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
)

type ExplorerSummary struct {
	Name          string `json:"name"`
	Namespace     string `json:"namespace"`
	PVCName       string `json:"pvcName"`
	Mode          string `json:"mode,omitempty"`
	Phase         string `json:"phase"`
	ReadOnly      bool   `json:"readOnly"`
	AgentEndpoint string `json:"agentEndpoint,omitempty"`
}

type ScopeSummary struct {
	Name           string `json:"name"`
	NamespaceCount int    `json:"namespaceCount"`
	ExplorerCount  int    `json:"explorerCount"`
	DeletionPolicy string `json:"deletionPolicy,omitempty"`
	DiscoveryMode  string `json:"discoveryMode,omitempty"`
}

func ToScopeSummary(s pvcv1.PVCExplorerScope) ScopeSummary {
	return ScopeSummary{
		Name:           s.Name,
		NamespaceCount: s.Status.NamespaceCount,
		ExplorerCount:  s.Status.ExplorerCount,
		DeletionPolicy: string(s.Spec.DeletionPolicy),
		DiscoveryMode:  string(s.Spec.Discovery.Mode),
	}
}

func ToSummary(e pvcv1.PVCExplorer) ExplorerSummary {
	return ExplorerSummary{
		Name:          e.Name,
		Namespace:     e.Namespace,
		PVCName:       e.Spec.PVCName,
		Mode:          string(e.Spec.Mode),
		Phase:         string(e.Status.Phase),
		ReadOnly:      e.Status.Mount.ReadOnly,
		AgentEndpoint: e.Status.AgentEndpoint,
	}
}
