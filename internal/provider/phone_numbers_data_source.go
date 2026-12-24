package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

type phoneNumbersDataSource struct{ dataSourceBase }

func newPhoneNumbersDataSource() datasource.DataSource { return &phoneNumbersDataSource{} }

type phoneNumbersModel struct {
	UsageTypes   types.Set         `tfsdk:"usage_types"`
	TollType     types.String      `tfsdk:"toll_type"`
	Status       types.String      `tfsdk:"status"`
	PhoneNumbers []phoneNumberItem `tfsdk:"phone_numbers"`
}

type phoneNumberItem struct {
	ID              types.String `tfsdk:"id"`
	PhoneNumber     types.String `tfsdk:"phone_number"`
	Type            types.String `tfsdk:"type"`
	UsageType       types.String `tfsdk:"usage_type"`
	TollType        types.String `tfsdk:"toll_type"`
	Status          types.String `tfsdk:"status"`
	Label           types.String `tfsdk:"label"`
	Primary         types.Bool   `tfsdk:"primary"`
	ExtensionID     types.String `tfsdk:"extension_id"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
}

func (d *phoneNumbersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_phone_numbers"
}

func (d *phoneNumbersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the phone numbers of the account, both company numbers and numbers assigned to extensions.",
		Attributes: map[string]schema.Attribute{
			"usage_types": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Only return numbers with these usage types, for example `MainCompanyNumber`, " +
					"`CompanyNumber`, `AdditionalCompanyNumber`, `DirectNumber` or `Inventory`.",
			},
			"toll_type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only return `Toll` or `TollFree` numbers.",
			},
			"status": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only return numbers in this state, for example `Normal`, `Pending` or `PortedIn`.",
			},
			"phone_numbers": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The matching phone numbers.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               str("Internal identifier of the phone number."),
						"phone_number":     str("The number in E.164 format."),
						"type":             str("Number type, for example `VoiceFax`."),
						"usage_type":       str("How the number is used."),
						"toll_type":        str("`Toll` or `TollFree`."),
						"status":           str("Number status."),
						"label":            str("Label given to the number."),
						"primary":          schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether this is the primary number of its extension."},
						"extension_id":     str("Identifier of the extension the number is assigned to."),
						"extension_number": str("Extension number the number is assigned to."),
					},
				},
			},
		},
	}
}

func (d *phoneNumbersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m phoneNumbersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	usage := setStrings(ctx, m.UsageTypes, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := d.client.PhoneNumbers(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral phone numbers", err, access{"ReadAccounts", "ReadCompanyPhoneNumbers"})
		return
	}
	numbers := make([]client.PhoneNumber, 0, len(all))
	for _, n := range all {
		if len(usage) > 0 && !slices.Contains(usage, n.UsageType) {
			continue
		}
		if known(m.TollType) && n.TollType != m.TollType.ValueString() {
			continue
		}
		if known(m.Status) && n.Status != m.Status.ValueString() {
			continue
		}
		numbers = append(numbers, n)
	}
	m.PhoneNumbers = make([]phoneNumberItem, 0, len(numbers))
	for _, n := range numbers {
		item := phoneNumberItem{
			ID:              idOrNull(n.ID),
			PhoneNumber:     strOrNull(n.PhoneNumber),
			Type:            strOrNull(n.Type),
			UsageType:       strOrNull(n.UsageType),
			TollType:        strOrNull(n.TollType),
			Status:          strOrNull(n.Status),
			Label:           strOrNull(n.Label),
			Primary:         boolOrNull(n.Primary),
			ExtensionID:     types.StringNull(),
			ExtensionNumber: types.StringNull(),
		}
		if n.Extension != nil {
			item.ExtensionID = idOrNull(n.Extension.ID)
			item.ExtensionNumber = strOrNull(n.Extension.ExtensionNumber)
		}
		m.PhoneNumbers = append(m.PhoneNumbers, item)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
