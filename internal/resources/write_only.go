package resources

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// writeOnlyVersionAttribute returns the <secret>_wo_version attribute, whose change is what tells Terraform that the write-only value changed
func writeOnlyVersionAttribute(secret string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Description: fmt.Sprintf("Version of %[1]s_wo. Because a write-only value is not stored, Terraform doesn't notice a new value until this number changes. Required together with %[1]s_wo.", secret),
		Optional:    true,
		Validators: []validator.Int64{
			int64validator.AtLeast(0),
			int64validator.AlsoRequires(path.MatchRoot(secret + "_wo")),
		},
	}
}

// writeOnlyValidators returns the rules every <secret>_wo attribute shares
// The version is required because Terraform can't see that a write-only value was removed, only that its version was
func writeOnlyValidators(secret string) []validator.String {
	return []validator.String{
		stringvalidator.ConflictsWith(path.MatchRoot(secret)),
		stringvalidator.AlsoRequires(path.MatchRoot(secret + "_wo_version")),
	}
}
