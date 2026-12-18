package apiClient

import (
	"bytes"
	"encoding/json"
)

// Resource
type CreateResourceResponse struct {
	Resource struct {
		Turbot TurbotResourceMetadata
	}
}

type UpdateResourceResponse struct {
	Resource struct {
		Turbot TurbotResourceMetadata
	}
}

type PutResourceResponse struct {
	Resource struct {
		Turbot TurbotResourceMetadata
	}
}

// note: the Resource property is just an interface{} - this is mapped manually into a Resource object,
// rather than unmarshalled. This is to allow for dynamic data types, while always having the Turbot property
type ReadResourceResponse struct {
	Resource interface{}
}

type ReadResourceListResponse struct {
	ResourceList struct {
		Items []Resource
	}
}

type ResourceResponse struct {
	Resource Resource
}

type Resource struct {
	Turbot TurbotResourceMetadata
	Data   map[string]interface{}
	Type   struct {
		Uri string
	}
}

type ResourceSchema struct {
	Resource struct {
		Turbot       TurbotResourceMetadata
		UpdateSchema interface{}
		CreateSchema interface{}
		Type         struct {
			Uri string
		}
	}
}

type ReadSerializableResourceResponse struct {
	Resource struct {
		Data   map[string]interface{}
		Turbot map[string]interface{}
		Tags   map[string]string
		Akas   []string
	}
}

type SerializableResource struct {
	Data     string
	Metadata string
	Tags     map[string]string
	Akas     []string
	Turbot   map[string]string
}

// Validation response
type ValidationResponse struct {
	Schema struct {
		QueryType struct {
			Name string
		}
	}
}

// Read

type ReadControlResponse struct {
	Control Control
}

type Control struct {
	State       string
	Reason      string
	Details     string
	ResourceId  string
	ResourceAka string
	Type        struct {
		Uri string
	}
	Turbot map[string]string
	Mute   interface{}
}

// Control mute

type MuteControlResponse struct {
	MuteControl MuteControl
}

type MuteControl struct {
	Mute  interface{}
	State string
	Type  struct {
		Uri string
	}
	Turbot map[string]string
}

// is the validation response successful?
func (response *ValidationResponse) isValid() bool {
	return response.Schema.QueryType.Name == "Query"
}

// ApiResponse
// used to unmarshall API error responses
type ApiResponse struct {
	Errors []Error
}

type Error struct {
	Message string
}

// PolicySetting
type PolicySettingResponse struct {
	PolicySetting PolicySetting
}

type FindPolicySettingResponse struct {
	PolicySettings struct {
		Items []PolicySetting
	}
}

type PolicySetting struct {
	Type struct {
		Uri string
		// Secret and SecretLevel are only populated by the without-secrets fallback read (see
		// ReadPolicySetting); the primary query does not request them. SecretLevel is one of
		// SECRET, CONFIDENTIAL or NONE; Secret (true) is equivalent to CONFIDENTIAL.
		Secret      bool
		SecretLevel string
	}
	Value              interface{}
	ValueSource        string
	Default            bool
	Precedence         string
	Template           string
	TemplateInput      interface{}
	Input              string
	Note               string
	ValidFromTimestamp string
	ValidToTimestamp   string
	Turbot             TurbotPolicyMetadata
}

// PolicyValue
type PolicyValueResponse struct {
	PolicyValue PolicyValue
}

type PolicyValue struct {
	Value      interface{}
	Precedence string
	State      string
	Reason     string
	Details    string
	Setting    PolicySetting
	Turbot     TurbotPolicyMetadata
}

// UnmarshalJSON reads the response with its value kept as written: a number arrives as a json.Number, so a whole
// number keeps every digit instead of passing through a float64 (12345678901 would become 1.2345678901e+10).
func (p *PolicyValue) UnmarshalJSON(data []byte) error {
	type plain PolicyValue
	aux := struct {
		*plain
		Value json.RawMessage
	}{plain: (*plain)(p)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	p.Value = nil
	if len(aux.Value) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(aux.Value))
	decoder.UseNumber()
	return decoder.Decode(&p.Value)
}

// PolicyType
type PolicyTypeResponse struct {
	PolicyType PolicyType
}

type FindPolicyTypeResponse struct {
	PolicyTypes struct {
		Items []PolicyType
	}
}
type PolicyType struct {
	ModUri string
	Turbot TurbotPolicyMetadata
}

// Mod
type InstallModResponse struct {
	Mod InstallModData
}

type InstallModData struct {
	Build  string
	Turbot TurbotResourceMetadata
}

type ReadModResponse struct {
	Mod Mod
}

type ModRegistryVersion struct {
	Status  string
	Version string
}

type ModVersionResponse struct {
	Versions struct {
		Items []ModRegistryVersion
	}
}

type UninstallModResponse struct {
	UninstallMod struct {
		Success bool
	}
}

type Mod struct {
	Org     string
	Mod     string
	Version string
	Parent  string
	Uri     string
}

// Grant
type CreateGrantResponse struct {
	Grants struct {
		Turbot TurbotGrantMetadata
	}
}

type ReadGrantResponse struct {
	Grant Grant
}

type Grant struct {
	Turbot            TurbotGrantMetadata
	PermissionTypeId  string
	PermissionLevelId string
}

// Active Grant
type ActivateGrantResponse struct {
	GrantActivate struct {
		Turbot TurbotActiveGrantMetadata
	}
}

type ReadActiveGrantResponse struct {
	ActiveGrant ActiveGrant
}

type ActiveGrant struct {
	Turbot TurbotActiveGrantMetadata
}

// Folder
type FolderResponse struct {
	Resource Folder
}

type Folder struct {
	Turbot      TurbotResourceMetadata
	Title       string
	Description string
	Parent      string
}

// Profile
type ProfileResponse struct {
	Resource Profile
}

type Profile struct {
	Turbot             TurbotResourceMetadata
	Title              string
	Parent             string
	Status             string
	Email              string
	GivenName          string
	DisplayName        string
	FamilyName         string
	MiddleName         string
	DirectoryPoolId    string
	ProfileId          string
	Picture            string
	ExternalId         string
	LastLoginTimestamp string
}

// Watches

type WatchResponse struct {
	Watch Watch
}

type Watch struct {
	Turbot      TurbotWatchMetadata
	Description string
	Filters     []string
	Handler     map[string]interface{}
}

// Smart folder

type SmartFolderResponse struct {
	SmartFolder SmartFolder
}

type SmartFolder struct {
	Turbot      TurbotResourceMetadata
	Title       string
	Description string
	Filters     []string
	Parent      string
}

// Smart folder attachment
type SmartFolderAttachment struct {
	Turbot      TurbotResourceMetadata
	Title       string
	Description string
	Filters     map[string]interface{}
	Parent      string
}

type CreateSmartFolderAttachResponse struct {
	SmartFolderAttach struct {
		Turbot TurbotResourceMetadata
	}
}

// Local directory
type LocalDirectoryResponse struct {
	Resource LocalDirectory
}

type LocalDirectory struct {
	Turbot            TurbotResourceMetadata
	Title             string
	Description       string
	Parent            string
	Status            string
	DirectoryType     string
	ProfileIdTemplate string
}

// Local directory user
type LocalDirectoryUserResponse struct {
	Resource LocalDirectoryUser
}

type LocalDirectoryUser struct {
	Turbot      TurbotResourceMetadata
	Parent      string
	Title       string
	Email       string
	Status      string
	DisplayName string
	GivenName   string
	MiddleName  string
	FamilyName  string
	Picture     string
}

// Saml directory
type SamlDirectoryResponse struct {
	Resource SamlDirectory
}

type SamlDirectory struct {
	Turbot                 TurbotResourceMetadata
	Title                  string
	Description            string
	Parent                 string
	Status                 string
	DirectoryType          string
	ProfileIdTemplate      string
	EntryPoint             string
	Certificate            string
	Issuer                 string
	GroupIdTemplate        string
	NameIdFormat           string
	SignRequests           *bool
	SignatureAlgorithm     string
	PoolId                 string
	ProfileGroupsAttribute string
	AllowGroupSyncing      bool
	AllowIdpInitiatedSso   bool
	GroupFilter            string
	// The three checks Guardrails makes on a sign-in response. A pointer, because a directory that has never had one
	// set may return null.
	RequiredSignedAuthenticationResponse *bool
	RequiredSignedAssertionResponse      *bool
	StrictAudienceValidation             *bool
}

// Google directory
type ReadGoogleDirectoryResponse struct {
	Directory GoogleDirectory
}

type GoogleDirectory struct {
	Turbot            TurbotResourceMetadata
	Parent            string
	Title             string
	ProfileIdTemplate string
	Description       string
	Status            string
	DirectoryType     string
	ClientID          string
	ClientSecret      string
	PoolId            string
	GroupIdTemplate   string
	LoginNameTemplate string
	HostedDomain      string
}

// Turbot directory
type TurbotDirectory struct {
	Turbot            TurbotResourceMetadata
	Title             string
	Description       string
	ProfileIdTemplate string
	Status            string
	Server            string
}

type TurbotDirectoryResponse struct {
	Resource TurbotDirectory
}

// Ldap directory
type LdapDirectory struct {
	Turbot                      TurbotResourceMetadata
	Title                       string
	Description                 string
	DirectoryType               string
	ProfileIdTemplate           string
	GroupProfileIdTemplate      string
	Url                         string
	Status                      string
	DistinguishedName           string
	Base                        string
	UserObjectFilter            string
	DisabledUserFilter          string
	UserMatchFilter             string
	UserSearchFilter            string
	UserSearchAttributes        []string
	GroupObjectFilter           string
	GroupSearchFilter           string
	GroupSyncFilter             string
	UserCanonicalNameAttribute  string
	UserEmailAttribute          string
	UserDisplayNameAttribute    string
	UserGivenNameAttribute      string
	UserFamilyNameAttribute     string
	GroupCanonicalNameAttribute string
	TlsEnabled                  bool
	TlsServerCertificate        string
	GroupMemberOfAttribute      string
	GroupMembershipAttribute    string
	ConnectivityTestFilter      string
	RejectUnauthorized          bool
	DisabledGroupFilter         string
}

type LdapDirectoryResponse struct {
	Resource LdapDirectory
}

// Group profile
type GroupProfile struct {
	Turbot         TurbotResourceMetadata
	Directory      string
	Title          string
	Status         string
	GroupProfileId string
}

type GroupProfileResponse struct {
	Resource GroupProfile
}

// Metadata
type TurbotResourceMetadata struct {
	Id                string
	ParentId          string
	Akas              []string
	Custom            map[string]interface{}
	Metadata          map[string]interface{}
	Tags              map[string]interface{}
	Title             string
	VersionId         string
	ActorIdentityId   string
	ActorPersonaId    string
	ActorRoleId       string
	ResourceParentAka string
	CreateTimestamp   string
	DeleteTimestamp   string
	UpdateTimestamp   string
	Path              string
	ResourceGroupIds  []string
	ResourceTypeId    string
	State             string
	Terraform         map[string]interface{}
}

type TurbotPolicyMetadata struct {
	Id         string
	ParentId   string
	ResourceId string
	Akas       []string
}

type TurbotGrantMetadata struct {
	Id         string
	ProfileId  string
	ResourceId string
}

type TurbotActiveGrantMetadata struct {
	Id         string
	GrantId    string
	ResourceId string
}

type TurbotWatchMetadata struct {
	Id         string
	ResourceId string
	FavoriteId string
}

// Policy pack attachment reads
//
// These back the `policyPack(id:)` and `resource(id:).attachedSmartFolders` queries used by
// the attachment resources. Both are typed structs (not interface{}) because the queries
// select `turbot { id akas }` directly rather than via a `get(path:)` resolver.
type PolicyPackIdentityResponse struct {
	PolicyPack struct {
		Turbot TurbotResourceMetadata
	}
}

type AttachedPolicyPacksResponse struct {
	// Pointer so a `resource: null` reply (a missing target, via notFound: RETURN_NULL) is
	// distinguishable from a target that exists with no attachments.
	Resource *struct {
		AttachedSmartFolders struct {
			// Next is non-empty when the server truncated the list. attachedSmartFolders takes
			// no paging arguments, so this is the only way to tell a complete list from a
			// truncated one - see ReadAttachedPolicyPacks.
			Paging struct {
				Next string
			}
			Items []struct {
				Turbot TurbotResourceMetadata
			}
		}
	}
}

type TypedFilterResponse struct {
	TypedFilter *TypedFilter
}

type TypedFilter struct {
	Turbot      TurbotResourceMetadata
	Title       string
	Description string
	Filter      string
	Type        string
}

type GuardrailResponse struct {
	Guardrail *Guardrail
}

type Guardrail struct {
	Turbot           TurbotResourceMetadata
	Title            string
	Description      string
	GracePeriod      string
	AccountFilter    string
	AccountFilterId  string
	ResourceFilter   string
	ResourceFilterId string
	// Severity is the guardrail's own severity, empty when it follows its type's. It is only read
	// from a server whose API has it (Guardrails 5.63 and later).
	Severity string
	// Data is the guardrail's own data: `resourceTypes` is the list of resource types it is limited
	// to, absent or null when it covers every type, and `notificationPlanId` is the notification
	// plan it chose, absent or null when it follows the default guardrail plan.
	Data     map[string]interface{}
	Type     *GuardrailType
	Settings struct {
		Items []GuardrailSetting
	}
}

type GuardrailSetting struct {
	Type struct {
		Uri string
	}
	Value         interface{}
	ValueSource   string
	IsCalculated  bool
	Template      string
	TemplateInput interface{}
}

type GuardrailTypeResponse struct {
	GuardrailType *GuardrailType
}

type GuardrailType struct {
	Uri         string
	PolicyTypes struct {
		Items []GuardrailSettingType
	}
}

type GuardrailSettingType struct {
	Uri                  string
	Schema               map[string]interface{}
	DefaultTemplate      string
	DefaultTemplateInput interface{}
}

type NotificationPlanResponse struct {
	Plan *NotificationPlan
}

type NotificationPlansResponse struct {
	Plans struct {
		Paging struct {
			Next string
		}
		Items []NotificationPlan
	}
}

// NotificationPlan is a plan as the API holds it. Rules and Reminders are JSON of any shape.
type NotificationPlan struct {
	Id          string
	Title       string
	Description string
	Kind        string
	IsDefault   bool
	BuiltIn     bool
	Akas        []string
	Rules       interface{}
	Reminders   interface{}
}

type NotificationTemplateResponse struct {
	Template *NotificationTemplate
}

type NotificationTemplatesResponse struct {
	Templates struct {
		Paging struct {
			Next string
		}
		Items []NotificationTemplate
	}
}

// NotificationTemplate is a template as the API holds it. Subject and Body are nil, not empty,
// when the caller may not read templates.
type NotificationTemplate struct {
	Id          string
	Title       string
	Description string
	Kind        string
	Sender      string
	Subject     *string
	Body        *string
	IsDefault   bool
	Shipped     bool
	Akas        []string
}

type FeatureFlagResponse struct {
	FeatureFlag *struct {
		Enabled bool
	}
}

type ExemptionResponse struct {
	Exemption *Exemption
}

// Exemption is an exemption as the API holds it. Effect reads back in lower case with spaces
// (`enforce if new`), Expires as a UTC timestamp, and Data holds `notificationPlanId`, the plan
// the exemption was given, where the server has plans. GuardrailIds is every guardrail it names,
// from every page.
type Exemption struct {
	Turbot           TurbotResourceMetadata
	Title            string
	Description      string
	ResourceFilter   string
	ResourceFilterId string
	Effect           string
	Reason           string
	Expires          string
	Data             map[string]interface{}
	Guardrails       struct {
		Paging struct {
			Next string
		}
		Items []struct {
			Turbot struct {
				Id string
			}
		}
	}
	GuardrailIds []string `json:"-"`
}
