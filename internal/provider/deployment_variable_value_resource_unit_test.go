// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	apiv1connect "buf.build/gen/go/orca/orca/connectrpc/go/orca/api/v1/apiv1connect"
	apiv1 "buf.build/gen/go/orca/orca/protocolbuffers/go/orca/api/v1"
	connect "connectrpc.com/connect"
	"github.com/ctrlplanedev/terraform-provider-ctrlplane/internal/api"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	testValueID      = "value-id"
	testVariableID   = "variable-id"
	testDeploymentID = "deployment-id"
)

// deploymentVariableValueFakeClient records the requests the resource sends.
// The owning deployment is only discoverable through GetDeploymentVariable,
// mirroring the engine: a value carries its variable ID, not its deployment ID.
type deploymentVariableValueFakeClient struct {
	apiv1connect.DeploymentServiceClient

	variableErr error
	getErr      error
	// valueVariableID overrides the variable the server says the value
	// belongs to; empty means testVariableID.
	valueVariableID string

	variableReqs []*apiv1.GetDeploymentVariableRequest
	getReqs      []*apiv1.GetDeploymentVariableValueRequest
	upsertReqs   []*apiv1.UpsertDeploymentVariableValueRequest
	deleteReqs   []*apiv1.DeleteDeploymentVariableValueRequest
}

func (c *deploymentVariableValueFakeClient) GetDeploymentVariable(_ context.Context, req *connect.Request[apiv1.GetDeploymentVariableRequest]) (*connect.Response[apiv1.GetDeploymentVariableResponse], error) {
	c.variableReqs = append(c.variableReqs, req.Msg)
	if c.variableErr != nil {
		return nil, c.variableErr
	}
	return connect.NewResponse(&apiv1.GetDeploymentVariableResponse{Variable: &apiv1.DeploymentVariable{
		Id: req.Msg.GetVariableId(), DeploymentId: testDeploymentID, Key: "REGION",
	}}), nil
}

func (c *deploymentVariableValueFakeClient) GetDeploymentVariableValue(_ context.Context, req *connect.Request[apiv1.GetDeploymentVariableValueRequest]) (*connect.Response[apiv1.GetDeploymentVariableValueResponse], error) {
	c.getReqs = append(c.getReqs, req.Msg)
	if c.getErr != nil {
		return nil, c.getErr
	}
	variableID := testVariableID
	if c.valueVariableID != "" {
		variableID = c.valueVariableID
	}
	return connect.NewResponse(&apiv1.GetDeploymentVariableValueResponse{Value: &apiv1.DeploymentVariableValue{
		Id: req.Msg.GetValueId(), DeploymentVariableId: variableID, Priority: 100, Value: structpb.NewStringValue("us-east"),
	}}), nil
}

func (c *deploymentVariableValueFakeClient) UpsertDeploymentVariableValue(_ context.Context, req *connect.Request[apiv1.UpsertDeploymentVariableValueRequest]) (*connect.Response[apiv1.UpsertDeploymentVariableValueResponse], error) {
	c.upsertReqs = append(c.upsertReqs, req.Msg)
	return connect.NewResponse(&apiv1.UpsertDeploymentVariableValueResponse{Id: req.Msg.GetValueId()}), nil
}

func (c *deploymentVariableValueFakeClient) DeleteDeploymentVariableValue(_ context.Context, req *connect.Request[apiv1.DeleteDeploymentVariableValueRequest]) (*connect.Response[apiv1.DeleteDeploymentVariableValueResponse], error) {
	c.deleteReqs = append(c.deleteReqs, req.Msg)
	return connect.NewResponse(&apiv1.DeleteDeploymentVariableValueResponse{}), nil
}

// newDeploymentVariableValueTest returns the resource wired to client and a
// state holding a literal value that belongs to testVariableID.
func newDeploymentVariableValueTest(t *testing.T, client *deploymentVariableValueFakeClient) (*DeploymentVariableValueResource, tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	r := &DeploymentVariableValueResource{workspace: &api.WorkspaceClient{ID: uuid.New(), Deployment: client}}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &DeploymentVariableValueResourceModel{
		ID:               types.StringValue(testValueID),
		VariableId:       types.StringValue(testVariableID),
		Priority:         types.Int64Value(100),
		ResourceSelector: optionalCELStringValue(""),
		LiteralValue:     types.DynamicValue(types.StringValue("us-east")),
		ReferenceValue:   types.ObjectNull(referenceValueAttrTypes),
	}); diags.HasError() {
		t.Fatal(diags)
	}
	return r, state
}

func assertVariableLookup(t *testing.T, client *deploymentVariableValueFakeClient) {
	t.Helper()
	if len(client.variableReqs) != 1 || client.variableReqs[0].GetVariableId() != testVariableID {
		t.Fatalf("want one GetDeploymentVariable for %q, got %v", testVariableID, client.variableReqs)
	}
}

func TestDeploymentVariableValueResourceCreateSendsDeploymentID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: state.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan(state)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	assertVariableLookup(t, client)
	if len(client.upsertReqs) != 1 || client.upsertReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("upsert must carry deployment_id %q, got %v", testDeploymentID, client.upsertReqs)
	}
	if len(client.getReqs) != 1 || client.getReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("read-after-create must carry deployment_id %q, got %v", testDeploymentID, client.getReqs)
	}
}

func TestDeploymentVariableValueResourceUpdateSendsDeploymentID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan(state), State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	assertVariableLookup(t, client)
	if len(client.upsertReqs) != 1 || client.upsertReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("upsert must carry deployment_id %q, got %v", testDeploymentID, client.upsertReqs)
	}
	if len(client.getReqs) != 1 || client.getReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("read-after-update must carry deployment_id %q, got %v", testDeploymentID, client.getReqs)
	}
}

func TestDeploymentVariableValueResourceReadSendsDeploymentID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	assertVariableLookup(t, client)
	if len(client.getReqs) != 1 || client.getReqs[0].GetValueId() != testValueID || client.getReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("get must carry deployment_id %q, got %v", testDeploymentID, client.getReqs)
	}
	var got DeploymentVariableValueResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatal(diags)
	}
	if got.ID.ValueString() != testValueID || got.VariableId.ValueString() != testVariableID {
		t.Fatalf("unexpected state: %+v", got)
	}
}

func TestDeploymentVariableValueResourceDeleteSendsDeploymentID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	assertVariableLookup(t, client)
	if len(client.deleteReqs) != 1 || client.deleteReqs[0].GetValueId() != testValueID || client.deleteReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("delete must carry deployment_id %q, got %v", testDeploymentID, client.deleteReqs)
	}
}

// A value deleted out of band answers NotFound on a correctly scoped read; the
// resource must leave state instead of erroring.
func TestDeploymentVariableValueResourceReadDropsDeletedValue(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{getErr: connect.NewError(connect.CodeNotFound, errors.New("no such value"))}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if len(client.getReqs) != 1 || client.getReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("get must carry deployment_id %q, got %v", testDeploymentID, client.getReqs)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatalf("resource should be removed from state, got %v", resp.State.Raw)
	}
}

// Deleting the variable removes its values, so a missing variable means the
// value is gone too.
func TestDeploymentVariableValueResourceReadDropsValueOfDeletedVariable(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{variableErr: connect.NewError(connect.CodeNotFound, errors.New("no such variable"))}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatalf("resource should be removed from state, got %v", resp.State.Raw)
	}
	if len(client.getReqs) != 0 {
		t.Fatalf("value must not be read without a deployment, got %v", client.getReqs)
	}
}

// PermissionDenied is an authorization failure, never evidence the value is
// gone: it must surface as an error and keep the resource in state.
func TestDeploymentVariableValueResourceReadKeepsStateOnPermissionDenied(t *testing.T) {
	denied := connect.NewError(connect.CodePermissionDenied, errors.New("access denied"))
	for name, client := range map[string]*deploymentVariableValueFakeClient{
		"variable lookup": {variableErr: denied},
		"value read":      {getErr: denied},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r, state := newDeploymentVariableValueTest(t, client)

			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), "Permission denied") {
				t.Fatalf("want a permission denied error, got %v", resp.Diagnostics)
			}
			if resp.State.Raw.IsNull() {
				t.Fatal("resource must stay in state")
			}
		})
	}
}

// Destroying a value whose variable is already gone has nothing left to
// delete and must not send an unscoped request.
func TestDeploymentVariableValueResourceDeleteSkipsValueOfDeletedVariable(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{variableErr: connect.NewError(connect.CodeNotFound, errors.New("no such variable"))}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if len(client.deleteReqs) != 0 {
		t.Fatalf("want no delete request, got %v", client.deleteReqs)
	}
}

func importDeploymentVariableValue(t *testing.T, client *deploymentVariableValueFakeClient, id string) resource.ImportStateResponse {
	t.Helper()
	ctx := context.Background()
	r := &DeploymentVariableValueResource{workspace: &api.WorkspaceClient{ID: uuid.New(), Deployment: client}}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

// The first read after import must already know the variable, because the
// deployment the engine authorizes against is resolved from it.
func TestDeploymentVariableValueResourceImportSetsVariableAndValueID(t *testing.T) {
	client := &deploymentVariableValueFakeClient{}
	resp := importDeploymentVariableValue(t, client, testVariableID+"/"+testValueID)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var id, variableID types.String
	ctx := context.Background()
	if diags := resp.State.GetAttribute(ctx, path.Root("id"), &id); diags.HasError() {
		t.Fatal(diags)
	}
	if diags := resp.State.GetAttribute(ctx, path.Root("variable_id"), &variableID); diags.HasError() {
		t.Fatal(diags)
	}
	if id.ValueString() != testValueID || variableID.ValueString() != testVariableID {
		t.Fatalf("id = %q, variable_id = %q", id.ValueString(), variableID.ValueString())
	}
}

func TestDeploymentVariableValueResourceImportRejectsMalformedID(t *testing.T) {
	for _, id := range []string{testValueID, "", "/", testVariableID + "/", "/" + testValueID, "a/b/c"} {
		t.Run(id, func(t *testing.T) {
			client := &deploymentVariableValueFakeClient{}
			resp := importDeploymentVariableValue(t, client, id)
			if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "<variable_id>/<value_id>") {
				t.Fatalf("want an import ID format error, got %v", resp.Diagnostics)
			}
			if len(client.variableReqs)+len(client.getReqs) != 0 {
				t.Fatal("a malformed import ID must not reach the API")
			}
		})
	}
}

// A value of another variable in the same deployment passes the engine's
// deployment check, so the read would succeed and quietly rewrite variable_id
// in state. Import must reject the pair instead.
func TestDeploymentVariableValueResourceImportRejectsValueOfOtherVariable(t *testing.T) {
	client := &deploymentVariableValueFakeClient{valueVariableID: "other-variable-id"}
	resp := importDeploymentVariableValue(t, client, testVariableID+"/"+testValueID)
	want := `value "value-id" belongs to variable "other-variable-id", not "variable-id"`
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), want) {
		t.Fatalf("want error containing %q, got %v", want, resp.Diagnostics)
	}
	if len(client.getReqs) != 1 || client.getReqs[0].GetValueId() != testValueID || client.getReqs[0].GetDeploymentId() != testDeploymentID {
		t.Fatalf("import must read the value in the variable's deployment, got %v", client.getReqs)
	}
}

func TestDeploymentVariableValueResourceImportReportsMissingValue(t *testing.T) {
	notFound := connect.NewError(connect.CodeNotFound, errors.New("not found"))
	for name, client := range map[string]*deploymentVariableValueFakeClient{
		"variable": {variableErr: notFound},
		"value":    {getErr: notFound},
	} {
		t.Run(name, func(t *testing.T) {
			resp := importDeploymentVariableValue(t, client, testVariableID+"/"+testValueID)
			if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), "Not found") {
				t.Fatalf("want a not found error, got %v", resp.Diagnostics)
			}
		})
	}
}

// Refresh is not import: Read keeps following the server's variable_id.
func TestDeploymentVariableValueResourceReadFollowsServerVariableID(t *testing.T) {
	ctx := context.Background()
	client := &deploymentVariableValueFakeClient{valueVariableID: "other-variable-id"}
	r, state := newDeploymentVariableValueTest(t, client)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var got DeploymentVariableValueResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatal(diags)
	}
	if got.VariableId.ValueString() != "other-variable-id" {
		t.Fatalf("variable_id = %q, want %q", got.VariableId.ValueString(), "other-variable-id")
	}
}
