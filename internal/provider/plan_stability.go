package provider

import (
	"context"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// blockState plans an unset computed attribute of a nested block as its prior state, null included, once the block is in state.
type blockState struct {
	sameKey string
}

// keepBlockState returns the modifier for attributes of a single nested block.
func keepBlockState() blockState { return blockState{} }

// keepElementState is keepBlockState for list elements, used only while the named sibling attribute is unchanged.
func keepElementState(sameKey string) blockState { return blockState{sameKey: sameKey} }

func (blockState) Description(context.Context) string {
	return "Keeps the prior value, including null, when the value is not set and its block already exists."
}

func (m blockState) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m blockState) applies(ctx context.Context, state tfsdk.State, plan tfsdk.Plan, p path.Path) bool {
	if state.Raw.IsNull() {
		return false
	}
	parent := p.ParentPath()
	if len(parent.Steps()) == 0 {
		return true
	}
	var before, after types.Object
	if state.GetAttribute(ctx, parent, &before).HasError() || before.IsNull() || before.IsUnknown() {
		return false
	}
	if m.sameKey == "" {
		return true
	}
	if plan.GetAttribute(ctx, parent, &after).HasError() || after.IsNull() || after.IsUnknown() {
		return false
	}
	was, is := before.Attributes()[m.sameKey], after.Attributes()[m.sameKey]
	return was != nil && is != nil && was.Equal(is)
}

func (m blockState) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.PlanValue.IsUnknown() && !req.ConfigValue.IsUnknown() && m.applies(ctx, req.State, req.Plan, req.Path) {
		resp.PlanValue = req.StateValue
	}
}

func (m blockState) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if req.PlanValue.IsUnknown() && !req.ConfigValue.IsUnknown() && m.applies(ctx, req.State, req.Plan, req.Path) {
		resp.PlanValue = req.StateValue
	}
}

func (m blockState) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.PlanValue.IsUnknown() && !req.ConfigValue.IsUnknown() && m.applies(ctx, req.State, req.Plan, req.Path) {
		resp.PlanValue = req.StateValue
	}
}

// keepPlanned copies every known planned value over what was read back after a write, so that state matches the plan.
func keepPlanned(planned, result any) {
	p, r := reflect.ValueOf(planned), reflect.ValueOf(result)
	if p.Kind() != reflect.Pointer || r.Kind() != reflect.Pointer || p.IsNil() || r.IsNil() || p.Type() != r.Type() {
		return
	}
	keepPlannedValue(p.Elem(), r.Elem())
}

func keepPlannedValue(p, r reflect.Value) {
	if p.CanInterface() {
		if v, ok := p.Interface().(attr.Value); ok {
			if !v.IsUnknown() && r.CanSet() {
				r.Set(p)
			}
			return
		}
	}
	switch p.Kind() {
	case reflect.Struct:
		for i := range p.NumField() {
			keepPlannedValue(p.Field(i), r.Field(i))
		}
	case reflect.Pointer:
		if !r.CanSet() {
			return
		}
		if p.IsNil() {
			r.Set(reflect.Zero(r.Type()))
			return
		}
		if r.IsNil() {
			r.Set(reflect.New(r.Type().Elem()))
		}
		keepPlannedValue(p.Elem(), r.Elem())
	case reflect.Slice:
		if !r.CanSet() {
			return
		}
		if p.IsNil() {
			r.Set(reflect.Zero(r.Type()))
			return
		}
		out := reflect.MakeSlice(r.Type(), p.Len(), p.Len())
		for i := range p.Len() {
			if i < r.Len() {
				out.Index(i).Set(r.Index(i))
			}
			keepPlannedValue(p.Index(i), out.Index(i))
		}
		r.Set(out)
	}
}
