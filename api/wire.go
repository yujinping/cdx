// Package api holds the JSON wire types and path constants shared by the cdx
// daemon (internal/web), the Viva desktop client and the CLI.
//
// 这个包只放数据结构与常量，不放逻辑。字段的 json tag 就是 /api/* 的对外契约：
// 改 tag 等于改 API，必须同步 internal/web 的 handler 与 api/testdata/*.json。
package api

import "encoding/json"

// ---------------------------------------------------------------- path 常量

// /api/* 路径常量。
const (
	PathEvents           = "/api/events"
	PathBootstrap        = "/api/bootstrap"
	PathCodexVersion     = "/api/codex-version"
	PathHealth           = "/api/health"
	PathDiag             = "/api/diag"
	PathPending          = "/api/pending"
	PathState            = "/api/state"
	PathFS               = "/api/fs"
	PathModelgwInstances = "/api/modelgw/instances"
	PathFiles            = "/api/files"
	PathFileSearch       = "/api/files/search"
	PathFile             = "/api/file"
	PathGitStatus        = "/api/git/status"
	PathGitDiff          = "/api/git/diff"
	PathGitBranches      = "/api/git/branches"
	PathGitCheckout      = "/api/git/checkout"
	PathSkills           = "/api/skills"
	PathCost             = "/api/cost"
	PathWorkspaces       = "/api/workspaces"
	PathSettings         = "/api/settings"
	PathThreads          = "/api/threads"
	PathThreadUsage      = "/api/thread-usage"
	PathThreadSearch     = "/api/thread-search"
	PathThreadChanges    = "/api/thread-changes"
	PathRPC              = "/api/rpc"
	PathRespond          = "/api/respond"
	PathAudit            = "/api/audit"
)

// ---------------------------------------------------------------- 通用结构

// Error 是失败响应的 error 对象。
type Error struct {
	Message string `json:"message"`
}

// ErrorResponse 是失败响应（HTTP 4xx/5xx，以及 200 但 ok=false 的软失败）。
type ErrorResponse struct {
	OK    bool  `json:"ok"`
	Error Error `json:"error"`
}

// PendingRequest 是 app-server 发起的 JSON-RPC 请求（审批、用户输入等）。
type PendingRequest struct {
	ID       json.RawMessage `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	ThreadID string          `json:"threadId"`
	TS       int64           `json:"ts"`
}

// OpenerInfo 描述一个 /api/open 可用的打开方式。
type OpenerInfo struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Available      bool   `json:"available"`
	Kind           string `json:"kind,omitempty"`
	DefaultBrowser bool   `json:"defaultBrowser,omitempty"`
}

// OpenPreferences 记住用户为 html / 普通文件选择的打开方式。
type OpenPreferences struct {
	HTML  string `json:"html,omitempty"`
	Files string `json:"files,omitempty"`
}

// ---------------------------------------------------------------- 健康/启动

// Health 是 GET /api/health 的响应。
type Health struct {
	OK        bool   `json:"ok"`
	Version   string `json:"version"`
	AppServer string `json:"appServer"`
	Pending   int    `json:"pending"`
	UptimeSec int    `json:"uptimeSec"`
	// Capabilities 列出本守护进程可用的接口能力。桌面端启动时比对它，
	// 缺项说明端口上跑的是升级前留下的旧进程。
	Capabilities []string `json:"capabilities"`
}

// 能力名。新增需要客户端配合的接口时写进 /api/health 的 capabilities。
const CapabilityFileSave = "file.save"

// Model 是 /api/bootstrap 里给前端模型选择器的模型条目。
type Model struct {
	Value          string   `json:"value"`
	Label          string   `json:"label"`
	Description    string   `json:"description"`
	IsDefault      bool     `json:"isDefault"`
	DefaultEffort  string   `json:"defaultEffort"`
	Efforts        []string `json:"efforts"`
	Provider       string   `json:"provider"`
	ProviderLabel  string   `json:"providerLabel"`
	Source         string   `json:"source"`
	SourceLabel    string   `json:"sourceLabel,omitempty"`
	Disabled       bool     `json:"disabled,omitempty"`
	DisabledReason string   `json:"disabledReason,omitempty"`
	VisionInput    string   `json:"visionInput,omitempty"`
	FunctionTools  string   `json:"functionTools,omitempty"`
	CustomTools    string   `json:"customTools,omitempty"`
	// Instance is the cdx-managed model instance that serves this model; empty
	// for Codex's own configuration sources.
	Instance       string `json:"instance,omitempty"`
	LoginSupported bool   `json:"loginSupported,omitempty"`
	LoginState     string `json:"loginState,omitempty"`
}

// ModelgwLoginResponse is the response of the model gateway account login
// endpoints. URL is only present while a login is pending; credentials never
// appear here.
type ModelgwLoginResponse struct {
	OK        bool   `json:"ok"`
	Status    string `json:"status"`
	URL       string `json:"url,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ModelSelection 是 POST /api/rpc 顶层包裹的模型对元数据，供 cdx 在
// app-server 重启后按选中的 provider 与模型恢复线程；永不进入 Codex params。
type ModelSelection struct {
	Source   string `json:"source,omitempty"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// CostPrice 是一个时段的每百万 token 单价（币种见 CostPricing.Currency）。
type CostPrice struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cachedInput"`
	Output      float64 `json:"output"`
}

// CostModelPrice 是一个模型的峰谷价格。
type CostModelPrice struct {
	Label   string    `json:"label"`
	Peak    CostPrice `json:"peak"`
	OffPeak CostPrice `json:"offPeak"`
}

// CostPricing 是 /api/cost 与 /api/bootstrap 里的定价表。
type CostPricing struct {
	Currency  string                    `json:"currency"`
	Timezone  string                    `json:"timezone"`
	PeakStart int                       `json:"peakStart"`
	PeakEnd   int                       `json:"peakEnd"`
	Models    map[string]CostModelPrice `json:"models"`
	Source    string                    `json:"source"`
	File      string                    `json:"file"`
	Note      string                    `json:"note,omitempty"`
}

// WorkspaceView 是侧边栏里的一个工作区。
type WorkspaceView struct {
	Path     string `json:"path"`
	AddedAt  int64  `json:"addedAt"`
	Exists   bool   `json:"exists"`
	Pinned   bool   `json:"pinned,omitempty"`
	PinnedAt int64  `json:"pinnedAt,omitempty"`
}

// WorkspacesPayload 是工作区列表与隐藏列表（/api/bootstrap 内嵌、/api/workspaces 顶层共用）。
type WorkspacesPayload struct {
	Workspaces []WorkspaceView `json:"workspaces"`
	Hidden     []string        `json:"hidden"`
}

// Bootstrap 是 GET /api/bootstrap 的响应：首屏一次拿全的启动数据。
type Bootstrap struct {
	OK                 bool              `json:"ok"`
	Version            string            `json:"version"`
	Node               string            `json:"node"`
	Platform           string            `json:"platform"`
	Home               string            `json:"home"`
	CodexHome          string            `json:"codexHome"`
	CWD                string            `json:"cwd"`
	KeyPresent         bool              `json:"keyPresent"`
	Account            json.RawMessage   `json:"account"`
	RequiresOpenaiAuth json.RawMessage   `json:"requiresOpenaiAuth"`
	Models             []Model           `json:"models"`
	DefaultModel       string            `json:"defaultModel"`
	DefaultSource      string            `json:"defaultSource"`
	Pricing            CostPricing       `json:"pricing"`
	Provider           string            `json:"provider"`
	RateLimits         json.RawMessage   `json:"rateLimits"`
	Workspaces         WorkspacesPayload `json:"workspaces"`
	Pending            []PendingRequest  `json:"pending"`
	Uploads            bool              `json:"uploads"`
	Openers            []OpenerInfo      `json:"openers"`
	DefaultOpener      string            `json:"defaultOpener"`
	OpenPreferences    OpenPreferences   `json:"openPreferences"`
}

// ---------------------------------------------------------------- 会话

// ThreadsResponse 是 GET /api/threads 的响应。
// 会话条目的具体形状由 app-server 决定，这里按原样透传。
type ThreadsResponse struct {
	OK              bool                       `json:"ok"`
	Data            []json.RawMessage          `json:"data"`
	NextCursor      json.RawMessage            `json:"nextCursor"`
	BackwardsCursor json.RawMessage            `json:"backwardsCursor"`
	ReadStates      map[string]json.RawMessage `json:"readStates"`
}

// ThreadSearchHit 是会话历史搜索的一条命中。
type ThreadSearchHit struct {
	TurnID  string `json:"turnId"`
	ItemID  string `json:"itemId"`
	Role    string `json:"role"`
	Snippet string `json:"snippet"`
	TS      string `json:"ts,omitempty"`
}

// ThreadSearchResponse 是 GET /api/thread-search 的响应。
type ThreadSearchResponse struct {
	OK        bool              `json:"ok"`
	Available bool              `json:"available"`
	Matches   []ThreadSearchHit `json:"matches"`
	Truncated bool              `json:"truncated"`
}

// ThreadChange 是会话里发生的一次文件变更。
type ThreadChange struct {
	Path   string          `json:"path"`
	Kind   json.RawMessage `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
}

// ThreadChangesResponse 是 GET /api/thread-changes 的响应。
type ThreadChangesResponse struct {
	OK       bool           `json:"ok"`
	Changes  []ThreadChange `json:"changes"`
	Complete bool           `json:"complete"`
}

// PendingResponse 是 GET /api/pending 的响应。
type PendingResponse struct {
	OK      bool             `json:"ok"`
	Pending []PendingRequest `json:"pending"`
}

// ThreadState 是 GET /api/state 暴露的一个会话注意力状态。
type ThreadState struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Cwd   string `json:"cwd"`
	State string `json:"state"`
	Since int64  `json:"since"`
}

// StateResponse 是 GET /api/state 的响应（dsh-auth 等外部观察者使用）。
type StateResponse struct {
	OK        bool          `json:"ok"`
	Worst     string        `json:"worst"`
	UpdatedAt int64         `json:"updated_at"`
	Sessions  []ThreadState `json:"sessions"`
}

// TokenCounts 是一组 token 计数（camelCase，与前端既有缓存形状一致）。
type TokenCounts struct {
	InputTokens           int64 `json:"inputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	CacheWriteInputTokens int64 `json:"cacheWriteInputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
	TotalTokens           int64 `json:"totalTokens"`
}

// UsageSnapshot 是会话 rollout 里最近一次 token_count 的快照。
type UsageSnapshot struct {
	Total              TokenCounts `json:"total"`
	Last               TokenCounts `json:"last"`
	ModelContextWindow int64       `json:"modelContextWindow,omitempty"`
}

// ThreadUsageResponse 是 GET /api/thread-usage 的响应；usage 为 null 表示没有 rollout。
type ThreadUsageResponse struct {
	OK    bool           `json:"ok"`
	Usage *UsageSnapshot `json:"usage"`
}

// ---------------------------------------------------------------- git

// GitFile 是 /api/git/status 里的一条变更文件。
type GitFile struct {
	Path              string `json:"path"`
	OldPath           string `json:"oldPath,omitempty"`
	Index             string `json:"index"`
	Worktree          string `json:"worktree"`
	Untracked         bool   `json:"untracked"`
	Conflicted        bool   `json:"conflicted"`
	Additions         int    `json:"additions"`
	Deletions         int    `json:"deletions"`
	StagedAdditions   int    `json:"stagedAdditions"`
	StagedDeletions   int    `json:"stagedDeletions"`
	WorktreeAdditions int    `json:"worktreeAdditions"`
	WorktreeDeletions int    `json:"worktreeDeletions"`
	Binary            bool   `json:"binary"`
}

// GitCounts 是 /api/git/status 的汇总计数。
type GitCounts struct {
	Total      int `json:"total"`
	Staged     int `json:"staged"`
	Unstaged   int `json:"unstaged"`
	Untracked  int `json:"untracked"`
	Conflicted int `json:"conflicted"`
}

// GitStatusResponse 是 GET /api/git/status 的响应。
// 仓库内（repo=true）时 root/prefix/branch 等字段齐全；非仓库（repo=false）时只返回 public 字段子集。
type GitStatusResponse struct {
	OK        bool      `json:"ok"`
	Repo      bool      `json:"repo"`
	CWD       string    `json:"cwd"`
	Root      string    `json:"root"`
	Prefix    string    `json:"prefix"`
	Branch    string    `json:"branch"`
	Detached  bool      `json:"detached"`
	Upstream  string    `json:"upstream"`
	Ahead     int       `json:"ahead"`
	Behind    int       `json:"behind"`
	Files     []GitFile `json:"files"`
	Counts    GitCounts `json:"counts"`
	Truncated bool      `json:"truncated"`
}

// GitDiffResponse 是 GET /api/git/diff 的响应。
type GitDiffResponse struct {
	OK        bool   `json:"ok"`
	Path      string `json:"path"`
	Staged    bool   `json:"staged"`
	Untracked bool   `json:"untracked"`
	Diff      string `json:"diff"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
}

// GitBranch 是分支选择器里的一个本地分支。
type GitBranch struct {
	Name     string `json:"name"`
	Current  bool   `json:"current"`
	Upstream string `json:"upstream,omitempty"`
}

// GitBranchesResponse 是 GET /api/git/branches 的响应。
type GitBranchesResponse struct {
	OK       bool        `json:"ok"`
	Repo     bool        `json:"repo"`
	CWD      string      `json:"cwd"`
	Root     string      `json:"root"`
	Branch   string      `json:"branch"`
	Detached bool        `json:"detached"`
	Branches []GitBranch `json:"branches"`
}

// ---------------------------------------------------------------- 文件

// DirEntry 是 /api/fs 文件选择器里的一条目录项。
type DirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Hidden bool   `json:"hidden"`
	Type   string `json:"type"`
}

// FSResponse 是 GET /api/fs 的响应。
type FSResponse struct {
	OK      bool       `json:"ok"`
	Path    string     `json:"path"`
	Parent  string     `json:"parent"`
	Entries []DirEntry `json:"entries"`
	Dirs    []DirEntry `json:"dirs"`
	Home    string     `json:"home"`
	Root    string     `json:"root"`
}

// FilesResponse 是 GET /api/files 的响应（@ 文件补全）。
type FilesResponse struct {
	OK    bool     `json:"ok"`
	CWD   string   `json:"cwd"`
	Files []string `json:"files"`
	Total int      `json:"total"`
}

// FileSearchEntry 是 GET /api/files/search 命中的一个文件或文件夹。
type FileSearchEntry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
}

// FileSearchResponse 是 GET /api/files/search 的响应（桌面文件搜索浮层）。
type FileSearchResponse struct {
	OK      bool              `json:"ok"`
	CWD     string            `json:"cwd"`
	Entries []FileSearchEntry `json:"entries"`
	Total   int               `json:"total"`
	Scanned int               `json:"scanned"`
}

// FileViewResponse 是 GET/PUT /api/file 的响应（右栏文本预览与保存）。
type FileViewResponse struct {
	OK       bool   `json:"ok"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
	Editable bool   `json:"editable"`
}

// FileSaveRequest 是 PUT /api/file 的请求。Revision 来自最近一次读取或保存。
type FileSaveRequest struct {
	CWD      string `json:"cwd"`
	Path     string `json:"path"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
}

// ---------------------------------------------------------------- 设置/工作区

// Settings 是 cdx 自己的开关（保存在状态目录，整个工作区一份）。
type Settings struct {
	GitIgnoreFilter         bool   `json:"gitIgnoreFilter"`
	ChangesTab              bool   `json:"changesTab"`
	KeepTitleOnShortCommand bool   `json:"keepTitleOnShortCommand"`
	PinnedMax               int    `json:"pinnedMax"`
	AttentionReadLimit      int    `json:"attentionReadLimit"`
	DefaultPermission       string `json:"defaultPermission"`
}

// SettingsResponse 是 GET /api/settings 的响应。
type SettingsResponse struct {
	OK       bool     `json:"ok"`
	Settings Settings `json:"settings"`
}

// WorkspacesResponse 是 GET /api/workspaces 的响应。
type WorkspacesResponse struct {
	OK         bool            `json:"ok"`
	Workspaces []WorkspaceView `json:"workspaces"`
	Hidden     []string        `json:"hidden"`
}

// ---------------------------------------------------------------- 费用/技能/诊断

// CostConfigItem 是 /api/cost 推荐的一个 Codex 配置项。
type CostConfigItem struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Current     json.RawMessage `json:"current"`
	Recommended json.RawMessage `json:"recommended"`
	Unit        string          `json:"unit,omitempty"`
	Why         string          `json:"why"`
	Status      string          `json:"status"`
	Apply       bool            `json:"apply"`
	Editable    bool            `json:"editable"`
}

// CostResponse 是 GET /api/cost 的响应。
type CostResponse struct {
	OK              bool             `json:"ok"`
	CodexHome       string           `json:"codexHome"`
	ConfigPath      string           `json:"configPath"`
	ConfigVersion   string           `json:"configVersion"`
	Provider        string           `json:"provider"`
	Model           string           `json:"model"`
	Items           []CostConfigItem `json:"items"`
	Pricing         CostPricing      `json:"pricing"`
	BackupsDir      string           `json:"backupsDir"`
	ReloadsSessions bool             `json:"reloadsSessions"`
}

// Skill 是 /api/skills 返回的一个技能。
type Skill struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	ShortDescription string `json:"shortDescription"`
	Path             string `json:"path"`
	Scope            string `json:"scope"`
}

// SkillsResponse 是 GET /api/skills 的响应。
type SkillsResponse struct {
	OK     bool              `json:"ok"`
	Skills []Skill           `json:"skills"`
	Errors []json.RawMessage `json:"errors"`
	CWD    string            `json:"cwd"`
	Cached bool              `json:"cached,omitempty"`
}

// DiagAppServer 是 /api/diag 里 app-server 子进程的资源信息；未启动时 pid=0、rssBytes=null。
type DiagAppServer struct {
	PID      int    `json:"pid"`
	RSSBytes *int64 `json:"rssBytes"`
}

// DiagResponse 是 GET /api/diag 的响应。
type DiagResponse struct {
	OK          bool          `json:"ok"`
	CdxRssBytes int64         `json:"cdxRssBytes"`
	AppServer   DiagAppServer `json:"appServer"`
	Goroutines  int           `json:"goroutines"`
	UptimeMs    int64         `json:"uptimeMs"`
	Threads     int           `json:"threads"`
}

// CodexVersionResponse 是 GET /api/codex-version 的响应。
type CodexVersionResponse struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Raw     string `json:"raw"`
}
