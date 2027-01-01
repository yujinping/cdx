package configured

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yujinping/cdx/internal/modelgw"
	"github.com/yujinping/cdx/internal/modelgw/host"
	"github.com/yujinping/cdx/internal/modelgw/qoder"
	"github.com/yujinping/cdx/internal/modelgw/workbuddy"
)

const FileName = "model-gateway-config.toml"

type configFile struct {
	Instances []instanceConfig `toml:"instances"`
}

type instanceConfig struct {
	ID             modelgw.InstanceID `toml:"id"`
	Adapter        string             `toml:"adapter"`
	DisplayName    string             `toml:"display_name"`
	BaseURL        string             `toml:"base_url"`
	Realm          string             `toml:"realm"`
	Mode           string             `toml:"mode"`
	CredentialFile string             `toml:"credential_file"`
	CredentialEnv  string             `toml:"credential_env"`
	Models         []modelConfig      `toml:"models"`
	ModelIDs       []string           `toml:"model_ids"`
}

type modelConfig struct {
	ID               modelgw.ModelID `toml:"id"`
	Vision           string          `toml:"vision"`
	MaxImages        int             `toml:"max_images"`
	MaxBytesPerImage int64           `toml:"max_bytes_per_image"`
	MaxTotalBytes    int64           `toml:"max_total_bytes"`
	MediaTypes       []string        `toml:"media_types"`
	ImageSources     []string        `toml:"image_sources"`
	ImagePlacements  []string        `toml:"image_placements"`
	FunctionTools    string          `toml:"function_tools"`
	CustomTools      string          `toml:"custom_tools"`
}

// Install registers configured provider instances with one process-local gateway
// host. A bad instance remains visible as unavailable and never prevents other
// instances from starting. Diagnostics intentionally omit paths and credentials.
func Install(gatewayHost *host.Host, path, stateDir string, lookupEnv func(string) (string, bool), client *http.Client) []error {
	if gatewayHost == nil {
		return []error{errors.New("模型网关不可用")}
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []error{errors.New("无法读取模型网关配置")}
	}
	var config configFile
	if err := toml.Unmarshal(raw, &config); err != nil {
		return []error{errors.New("模型网关配置格式无效")}
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if client == nil {
		client = http.DefaultClient
	}
	dir := filepath.Dir(path)
	warnings := make([]error, 0)
	for _, item := range config.Instances {
		if strings.TrimSpace(string(item.ID)) == "" {
			warnings = append(warnings, errors.New("模型网关实例缺少 ID"))
			continue
		}
		adapter, buildErr := buildAdapter(item, dir, stateDir, lookupEnv, client)
		if buildErr != nil {
			adapter = unavailableAdapter{reason: buildErr}
			warnings = append(warnings, fmt.Errorf("模型网关实例 %s 不可用：%v", item.ID, buildErr))
		}
		err := gatewayHost.Register(host.InstanceConfig{
			ID: item.ID, DisplayName: item.DisplayName, AdapterName: strings.TrimSpace(item.Adapter),
		}, adapter)
		if err != nil {
			if errors.Is(err, modelgw.ErrInstanceExists) {
				warnings = append(warnings, fmt.Errorf("模型网关实例 %s 重复", item.ID))
			} else {
				warnings = append(warnings, fmt.Errorf("模型网关实例 %s 无法注册", item.ID))
			}
		}
	}
	return warnings
}

func buildAdapter(item instanceConfig, dir, stateDir string, lookupEnv func(string) (string, bool), client *http.Client) (modelgw.Adapter, error) {
	capabilities, err := parseModelCapabilities(item.Models)
	if err != nil {
		return nil, err
	}
	credentialFile := ResolveCredentialPath(stateDir, dir, item.ID, item.Adapter, item.CredentialFile)
	if err := checkCredentialPermissions(credentialFile); err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(item.Adapter)) {
	case "workbuddy":
		realm := workbuddy.Realm(strings.ToLower(strings.TrimSpace(item.Realm)))
		if realm == "" {
			realm = workbuddy.RealmCN
		}
		if realm != workbuddy.RealmCN && realm != workbuddy.RealmGlobal {
			return nil, errors.New("WorkBuddy realm 配置无效")
		}
		account, err := workbuddy.NewFileAccount(workbuddy.FileAccountConfig{
			Path: credentialFile, Realm: realm, BaseURL: item.BaseURL, Client: client,
		})
		if err != nil {
			return nil, errors.New("WorkBuddy 凭据不可用")
		}
		return withModelAllowlist(workbuddy.New(workbuddy.Config{BaseURL: item.BaseURL, Realm: realm, Capabilities: capabilities}, account, client), item.ModelIDs), nil
	case "qoder":
		key := ""
		if name := strings.TrimSpace(item.CredentialEnv); name != "" {
			key, _ = lookupEnv(name)
		} else if credentialFile != "" {
			if data, err := os.ReadFile(credentialFile); err == nil {
				key = strings.TrimSpace(string(data))
			}
		}
		account := qoder.NewServiceAccount(key, item.BaseURL, client)
		adapter, err := qoder.New(qoder.Config{
			BaseURL: item.BaseURL, HTTPClient: client, Mode: item.Mode, Capabilities: capabilities,
		}, account)
		if err != nil {
			return nil, errors.New("Qoder 模型接口配置无效")
		}
		return withModelAllowlist(adapter, item.ModelIDs), nil
	default:
		return nil, errors.New("adapter 类型未安装")
	}
}

func withModelAllowlist(adapter modelgw.Adapter, ids []string) modelgw.Adapter {
	if len(ids) == 0 {
		return adapter
	}
	models := make([]modelgw.ModelID, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			models = append(models, modelgw.ModelID(id))
		}
	}
	return modelgw.WithModelAllowlist(adapter, models)
}

func checkCredentialPermissions(path string) error {
	if path == "" || runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("凭据文件必须是仅当前用户可读写的普通文件")
	}
	return nil
}

func parseModelCapabilities(models []modelConfig) (map[modelgw.ModelID]modelgw.ModelCapabilities, error) {
	if len(models) == 0 {
		return nil, nil
	}
	capabilities := make(map[modelgw.ModelID]modelgw.ModelCapabilities, len(models))
	for _, item := range models {
		if item.ID == "" {
			return nil, errors.New("模型能力声明缺少模型 ID")
		}
		if _, exists := capabilities[item.ID]; exists {
			return nil, errors.New("模型能力声明重复")
		}
		vision, err := parseCapabilityState(item.Vision, "图片")
		if err != nil {
			return nil, err
		}
		functionTools, err := parseCapabilityState(item.FunctionTools, "函数工具")
		if err != nil {
			return nil, err
		}
		customTools, err := parseCapabilityState(item.CustomTools, "custom tool")
		if err != nil {
			return nil, err
		}
		hasVisionDetails := item.MaxImages != 0 || item.MaxBytesPerImage != 0 || item.MaxTotalBytes != 0 ||
			len(item.MediaTypes) != 0 || len(item.ImageSources) != 0 || len(item.ImagePlacements) != 0
		if vision == "" && hasVisionDetails {
			return nil, errors.New("图片限制缺少 vision 状态")
		}
		if vision != "" && vision != modelgw.CapabilitySupported && hasVisionDetails {
			return nil, errors.New("非支持的图片状态不能声明图片限制")
		}
		if vision == modelgw.CapabilitySupported {
			if item.MaxImages <= 0 || item.MaxBytesPerImage <= 0 || item.MaxTotalBytes <= 0 ||
				item.MaxTotalBytes < item.MaxBytesPerImage || len(item.MediaTypes) == 0 ||
				len(item.ImageSources) == 0 || len(item.ImagePlacements) == 0 {
				return nil, errors.New("已确认的图片能力必须声明完整限制")
			}
			if !validImageTypes(item.MediaTypes) || !validImageSources(item.ImageSources) || !validImagePlacements(item.ImagePlacements) {
				return nil, errors.New("图片限制包含适配器不支持的值")
			}
		}
		if vision == "" && functionTools == "" && customTools == "" {
			return nil, errors.New("模型能力声明为空")
		}
		override := modelgw.ModelCapabilities{
			Tools: modelgw.ToolSupport{Function: functionTools, Custom: customTools},
		}
		if vision != "" {
			override.Vision.State = vision
			if vision == modelgw.CapabilitySupported {
				override.Vision.MaxImages = item.MaxImages
				override.Vision.MaxBytesPerImage = item.MaxBytesPerImage
				override.Vision.MaxTotalBytes = item.MaxTotalBytes
				override.Vision.MediaTypes = append([]string(nil), item.MediaTypes...)
				for _, value := range item.ImageSources {
					override.Vision.Sources = append(override.Vision.Sources, modelgw.ImageSource(value))
				}
				for _, value := range item.ImagePlacements {
					override.Vision.Placements = append(override.Vision.Placements, modelgw.ImagePlacement(value))
				}
			}
		}
		capabilities[item.ID] = override
	}
	return capabilities, nil
}

func validImageTypes(values []string) bool {
	for _, value := range values {
		mediaType, _, err := mime.ParseMediaType(value)
		if err != nil || !strings.HasPrefix(strings.ToLower(mediaType), "image/") {
			return false
		}
	}
	return true
}

func validImageSources(values []string) bool {
	for _, value := range values {
		if value != string(modelgw.ImageSourceData) && value != string(modelgw.ImageSourceURL) {
			return false
		}
	}
	return true
}

func validImagePlacements(values []string) bool {
	for _, value := range values {
		if value != string(modelgw.ImagePlacementMessage) && value != string(modelgw.ImagePlacementToolResult) {
			return false
		}
	}
	return true
}

func parseCapabilityState(value, label string) (modelgw.CapabilityState, error) {
	state := modelgw.CapabilityState(strings.ToLower(strings.TrimSpace(value)))
	switch state {
	case "", modelgw.CapabilityUnknown, modelgw.CapabilityUnsupported, modelgw.CapabilitySupported:
		return state, nil
	default:
		return "", fmt.Errorf("%s能力状态无效", label)
	}
}

// ResolveCredentialPath returns an instance's credential file: an explicit
// credential_file (relative to the config directory), or for WorkBuddy the
// default under the cdx state directory. Qoder without an explicit file has no
// file credential (it uses credential_env).
func ResolveCredentialPath(stateDir, configDir string, id modelgw.InstanceID, adapter, credentialFile string) string {
	if path := credentialPath(credentialFile, configDir); path != "" {
		return path
	}
	if strings.EqualFold(strings.TrimSpace(adapter), "workbuddy") && stateDir != "" {
		return filepath.Join(stateDir, "modelgw", "credentials", string(id)+".json")
	}
	return ""
}

// Instance is one configured model gateway instance as the CLI sees it.
type Instance struct {
	ID             modelgw.InstanceID
	Adapter        string
	DisplayName    string
	BaseURL        string
	Realm          string
	CredentialFile string
}

// LoadInstances reads the configured instances from the model gateway config
// file. A missing file yields no instances and no error. Credentials are never
// part of this description.
func LoadInstances(path string) ([]Instance, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("无法读取模型网关配置")
	}
	var config configFile
	if err := toml.Unmarshal(raw, &config); err != nil {
		return nil, errors.New("模型网关配置格式无效")
	}
	out := make([]Instance, 0, len(config.Instances))
	for _, item := range config.Instances {
		out = append(out, Instance{
			ID: item.ID, Adapter: strings.TrimSpace(item.Adapter), DisplayName: item.DisplayName,
			BaseURL: item.BaseURL, Realm: item.Realm, CredentialFile: item.CredentialFile,
		})
	}
	return out, nil
}

func credentialPath(value, dir string) string {
	value = strings.TrimSpace(value)
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(dir, value)
}

type unavailableAdapter struct {
	reason error
}

func (a unavailableAdapter) ListModels(context.Context, modelgw.InstanceID) ([]modelgw.Model, error) {
	return nil, a.reason
}

func (a unavailableAdapter) Open(context.Context, modelgw.InstanceID, modelgw.ModelID, modelgw.TurnRequest) (modelgw.TurnStream, error) {
	return nil, a.reason
}
