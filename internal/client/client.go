package client

import (
	pvcv1 "github.com/pvc-explorer-operator/pvc-explorer/api/v1alpha1"
)

type ExplorerSummary struct {
	Name      string
	Namespace string
	PVCName   string
	Phase     string
	ReadOnly  bool
	AgentEndpoint string
}

func ToSummary(e pvcv1.PVCExplorer) ExplorerSummary {
	return ExplorerSummary{
		Name:      e.Name,
		Namespace: e.Namespace,
		PVCName:   e.Spec.PVCName,
		Phase:     string(e.Status.Phase),
		ReadOnly:  e.Status.Mount.ReadOnly,
		AgentEndpoint: e.Status.AgentEndpoint,
	}
}
