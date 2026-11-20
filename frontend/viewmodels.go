package main

// Структуры представления страниц для шаблонов html/template

type PageChromeViewModel struct {
	PageTitle      string
	NavBuildsClass string
	NavWSClass     string
	NavUsersClass  string
	BannerClass    string
	BannerText     string
}

type LoginPageViewModel struct {
	PageTitle   string
	BannerClass string
	BannerText  string
}

// 1. Сборки: список, карточка и форма

type BuildListRowViewModel struct {
	ID            int
	Name          string
	Status        string
	StatusCSS     string
	LayersCount   int
	UpdatedAtText string
	ViewLink      string
}

type BuildsListPageViewModel struct {
	Chrome PageChromeViewModel
	Builds []BuildListRowViewModel
}

type LayerDetailViewModel struct {
	LayerName     string
	LayerType     string
	TypeBadgeCSS  string
	ConfigContent string
	FilePath      string
	Checksum      string
}

type BuildDetailPageViewModel struct {
	Chrome        PageChromeViewModel
	ID            int
	Name          string
	Status        string
	StatusCSS     string
	BuildLog      string
	ErrorMessage  string
	CreatedAtText string
	UpdatedAtText string
	EditLink      string
	Layers        []LayerDetailViewModel
}

type BuildFormPageViewModel struct {
	Chrome            PageChromeViewModel
	FormTitle         string
	FormAction        string
	BuildID           int
	BuildName         string
	LayerName         string
	TypeSysextSelect  string
	TypeConfextSelect string
	ConfigContent     string
	ExtraLayerName    string
	ExtraSysextSelect string
	ExtraConfSelect   string
	ExtraConfig       string
	CancelLink        string
}

// 2. Рабочие станции: список, карточка (с телеметрией и сверкой слоев) и форма

type BuildOptionViewModel struct {
	ID           int
	Name         string
	SelectedAttr string
}

type WorkstationListRowViewModel struct {
	ID                 int
	MACAddress         string
	Hostname           string
	AssignedBuildLabel string
	DeploymentStatus   string
	DeploymentCSS      string
	ComplianceLabel    string
	ComplianceCSS      string
	UpdatedAtText      string
	ViewLink           string
}

type WorkstationsListPageViewModel struct {
	Chrome       PageChromeViewModel
	Workstations []WorkstationListRowViewModel
	BuildOptions []BuildOptionViewModel
}

type LayerComparisonRowViewModel struct {
	LayerName        string
	LayerType        string
	ExpectedChecksum string
	ActualChecksum   string
	SyncStatusLabel  string
	SyncStatusCSS    string
}

type WorkstationDetailPageViewModel struct {
	Chrome              PageChromeViewModel
	ID                  int
	Hostname            string
	MACAddress          string
	AssignedBuildLabel  string
	DeploymentStatus    string
	DeploymentBadgeCSS  string
	WakeOnLanLabel      string
	WakeOnLanBadgeCSS   string
	ComplianceLabel     string
	ComplianceBadgeCSS  string
	TelemetryStatusText string
	LastHeartbeatText   string
	RegisteredAtText    string
	UpdatedAtText       string
	EditLink            string
	IPXEScript          string
	ManifestJSON        string
	LayerComparisons    []LayerComparisonRowViewModel
	SampleLayerName     string
	SampleLayerType     string
	SampleChecksum      string
}

type WorkstationFormPageViewModel struct {
	Chrome         PageChromeViewModel
	FormTitle      string
	FormAction     string
	WorkstationID  int
	MACAddress     string
	MACReadonly    string
	Hostname       string
	BuildOptions   []BuildOptionViewModel
	WakeOnLanCheck string
	CancelLink     string
}

// 3. Пользователи: список, карточка и форма

type UserListRowViewModel struct {
	ID                 int
	Username           string
	Role               string
	RoleBadgeCSS       string
	WorkstationsCount  int
	CreatedAtText      string
	ViewLink           string
}

type UsersListPageViewModel struct {
	Chrome PageChromeViewModel
	Users  []UserListRowViewModel
}

type AssignedWorkstationItemViewModel struct {
	ID         int
	Hostname   string
	MACAddress string
	ViewLink   string
}

type UserDetailPageViewModel struct {
	Chrome               PageChromeViewModel
	ID                   int
	Username             string
	Role                 string
	RoleBadgeCSS         string
	CreatedAtText        string
	EditLink             string
	AssignedWorkstations []AssignedWorkstationItemViewModel
}

type WorkstationCheckboxViewModel struct {
	WorkstationID int
	Label         string
	CheckedAttr   string
}

type UserFormPageViewModel struct {
	Chrome                PageChromeViewModel
	FormTitle             string
	FormAction            string
	UserID                int
	Username              string
	PasswordHint          string
	PasswordRequiredAttr  string
	RoleOperatorSelect    string
	RoleAdminSelect       string
	WorkstationCheckboxes []WorkstationCheckboxViewModel
	CancelLink            string
}
