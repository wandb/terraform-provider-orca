// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"testing"

	apiv1connect "buf.build/gen/go/orca/orca/connectrpc/go/orca/api/v1/apiv1connect"
	apiv1 "buf.build/gen/go/orca/orca/protocolbuffers/go/orca/api/v1"
	connect "connectrpc.com/connect"
	"github.com/ctrlplanedev/terraform-provider-ctrlplane/internal/api"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type deploymentVariableDeleteClient struct {
	apiv1connect.DeploymentServiceClient
	deleteReqs []*apiv1.DeleteDeploymentVariableRequest
}

func (c *deploymentVariableDeleteClient) DeleteDeploymentVariable(_ context.Context, req *connect.Request[apiv1.DeleteDeploymentVariableRequest]) (*connect.Response[apiv1.DeleteDeploymentVariableResponse], error) {
	c.deleteReqs = append(c.deleteReqs, req.Msg)
	return connect.NewResponse(&apiv1.DeleteDeploymentVariableResponse{}), nil
}

// The engine authorizes DeleteDeploymentVariable at the deployment level
// (WB-39836): a request without deployment_id is rejected with
// PermissionDenied.
func TestDeploymentVariableResourceDeleteSendsDeploymentID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableDeleteClient{}
	workspaceID := uuid.New()
	r := &DeploymentVariableResource{workspace: &api.WorkspaceClient{ID: workspaceID, Deployment: client}}

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &DeploymentVariableResourceModel{
		ID:           types.StringValue("variable-id"),
		DeploymentId: types.StringValue("deployment-id"),
		Key:          types.StringValue("IMAGE_TAG"),
		Description:  types.StringNull(),
	}); diags.HasError() {
		t.Fatal(diags)
	}

	resp := resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if len(client.deleteReqs) != 1 {
		t.Fatalf("got %d delete requests, want 1", len(client.deleteReqs))
	}
	got := client.deleteReqs[0]
	if got.GetWorkspaceId() != workspaceID.String() || got.GetVariableId() != "variable-id" {
		t.Fatalf("unexpected request: %v", got)
	}
	if got.GetDeploymentId() != "deployment-id" {
		t.Fatalf("deployment_id = %q, want %q", got.GetDeploymentId(), "deployment-id")
	}
}
