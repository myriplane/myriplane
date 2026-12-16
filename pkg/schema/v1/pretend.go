// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenantspec "github.com/myriplane/pkg/apispec/v1/tenant"
)

type PretendAction struct {
	TenantName  string
	ClusterName string
	VCName      string
	Action      string
}

type currentVCEntry struct {
	globalName string
	vcId       *apiobjects.VCId
}

type vcKey struct {
	cluster string
	name    string
}

// PretendPatchTenant fetches the current tenant state from the server,
// computes the diff against the manifest, and prints a per-VC action table.
// Used for the gRPC --pretend path.
func PretendPatchTenant(ctx context.Context, svc tenantspec.TenantServiceClient, req *tenantspec.PatchTenantRequest) error {
	listResp, err := svc.ListTenants(ctx, &tenantspec.ListTenantsRequest{})
	if err != nil {
		fmt.Printf("Warning: could not fetch current tenant state for preview: %v\n", err)
		fmt.Printf("Request: PatchTenant(%+v)\n", req)
		fmt.Printf("Did not send. --pretend\n")
		return nil
	}

	var currentTenant *apiobjects.Tenant
	if req.Tenant != nil {
		for _, t := range listResp.Tenants {
			if t.Name == req.Tenant.Name {
				currentTenant = t
				break
			}
		}
	}

	actions := computePretendActions(req, currentTenant, listResp.Tenants)
	printVCActionTable(actions, true)
	return nil
}

// PrintAppliedSummary prints a post-patch summary table showing every VC from
// the request as "applied". Call after PatchTenant succeeds.
func PrintAppliedSummary(req *tenantspec.PatchTenantRequest) {
	var actions []PretendAction
	for _, vc := range req.VirtualClusters {
		actions = append(actions, PretendAction{
			TenantName:  req.Tenant.Name,
			ClusterName: vc.ClusterName,
			VCName:      vc.Name,
			Action:      "applied",
		})
	}
	printVCActionTable(actions, false)
}

// computePretendActions compares the manifest VCs against the current tenant
// state and returns the planned action for every VC involved.
//
// Possible actions:
//
//	create         – VC in manifest, not currently associated
//	unchanged      – VC in manifest and already associated
//	keep           – VC associated but not in manifest (merge mode, kept as-is)
//	detach         – VC associated but not in manifest (reconcile mode, detached)
//	delete         – VC associated but not in manifest (reconcile + prune, sole-owned, will be deleted)
//	detach (shared)– VC associated but not in manifest (reconcile + prune, shared, detach only)
func computePretendActions(req *tenantspec.PatchTenantRequest, currentTenant *apiobjects.Tenant, allTenants []*apiobjects.Tenant) []PretendAction {
	var actions []PretendAction

	isReconcile := req.ReconcileVCAssociations()
	isPrune := req.PruneDetachedVCs()

	manifestSet := make(map[vcKey]bool)
	for _, vc := range req.VirtualClusters {
		manifestSet[vcKey{vc.ClusterName, vc.Name}] = true
	}

	currentByKey := make(map[vcKey]currentVCEntry)
	if currentTenant != nil && currentTenant.VirtualClusters != nil {
		for globalName, vcId := range currentTenant.VirtualClusters {
			key := vcKey{vcId.ClusterName, vcId.Name}
			currentByKey[key] = currentVCEntry{globalName, vcId}
		}
	}

	for _, vc := range req.VirtualClusters {
		key := vcKey{vc.ClusterName, vc.Name}
		action := "create"
		if _, exists := currentByKey[key]; exists {
			action = "unchanged"
		}
		actions = append(actions, PretendAction{
			TenantName:  req.Tenant.Name,
			ClusterName: vc.ClusterName,
			VCName:      vc.Name,
			Action:      action,
		})
	}

	if currentTenant != nil && currentTenant.VirtualClusters != nil {
		for globalName, vcId := range currentTenant.VirtualClusters {
			key := vcKey{vcId.ClusterName, vcId.Name}
			if manifestSet[key] {
				continue
			}

			var action string
			switch {
			case !isReconcile:
				action = "keep"
			case isPrune && isVCSharedClientSide(globalName, currentTenant.Uuid, allTenants):
				action = "detach (shared)"
			case isPrune:
				action = "delete"
			default:
				action = "detach"
			}

			actions = append(actions, PretendAction{
				TenantName:  req.Tenant.Name,
				ClusterName: vcId.ClusterName,
				VCName:      vcId.Name,
				Action:      action,
			})
		}
	}

	return actions
}

func isVCSharedClientSide(vcGlobalName string, excludeTenantUUID string, allTenants []*apiobjects.Tenant) bool {
	for _, t := range allTenants {
		if t.Uuid == excludeTenantUUID {
			continue
		}
		if t.VirtualClusters != nil {
			if _, exists := t.VirtualClusters[vcGlobalName]; exists {
				return true
			}
		}
	}
	return false
}

func actionLabel(base string, pretend bool) string {
	if pretend {
		return base + " (pretend)"
	}
	switch base {
	case "create":
		return "created"
	case "unchanged":
		return "unchanged"
	case "keep":
		return "kept"
	case "detach":
		return "detached"
	case "delete":
		return "deleted"
	case "detach (shared)":
		return "detached (shared)"
	default:
		return base
	}
}

func printVCActionTable(actions []PretendAction, pretend bool) {
	if len(actions) == 0 {
		if pretend {
			fmt.Println("No actions to perform (pretend)")
		}
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "TENANT\tCLUSTER\tVC-NAME\tACTION\n")
	for _, a := range actions {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", a.TenantName, a.ClusterName, a.VCName, actionLabel(a.Action, pretend))
	}
	_ = w.Flush()
}
