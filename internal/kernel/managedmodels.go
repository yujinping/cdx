package kernel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	mg "github.com/yujinping/cdx/internal/modelgw"
	"github.com/yujinping/cdx/internal/modelgw/codexcatalog"
)

const modelSourceManagedPrefix = "managed:"

func (k *Kernel) managedModelChoices(ctx context.Context) []ModelChoice {
	if k.cfg.ManagedProviders == nil {
		return nil
	}
	infos := append([]mg.InstanceInfo(nil), k.cfg.ManagedProviders.Instances()...)
	sort.Slice(infos, func(i, j int) bool { return infos[i].ID < infos[j].ID })
	catalog := k.cfg.ManagedProviders.Catalog(ctx)
	issues := make(map[mg.InstanceID]error, len(catalog.Issues))
	for _, issue := range catalog.Issues {
		issues[issue.Instance] = issue.Err
	}
	modelsByInstance := make(map[mg.InstanceID][]mg.Model, len(infos))
	for _, model := range catalog.Models {
		modelsByInstance[model.Key.Instance] = append(modelsByInstance[model.Key.Instance], model)
	}
	choices := make([]ModelChoice, 0)
	for _, info := range infos {
		name := strings.TrimSpace(info.DisplayName)
		if name == "" {
			name = string(info.ID)
		}
		target, targetErr := k.cfg.ManagedProviders.Target(info.ID)
		models := modelsByInstance[info.ID]
		if len(models) == 0 {
			reason := "模型目录暂不可用"
			if err := issues[info.ID]; err != nil {
				reason = managedFailureReason(err)
			}
			choices = append(choices, ModelChoice{
				ProviderName: name, Label: name, SourceID: modelSourceManagedPrefix + string(info.ID), SourceLabel: name,
				Disabled: true, DisabledReason: reason, InstanceID: string(info.ID), AdapterName: info.AdapterName,
			})
			continue
		}
		for _, model := range models {
			label := model.DisplayName
			if label == "" {
				label = string(model.Key.Model)
			}
			choice := ModelChoice{
				ProviderID: target.ProviderID, ProviderName: name, Value: string(model.Key.Model), Label: label,
				Description: "由 cdx 本地模型网关提供", SourceID: modelSourceManagedPrefix + string(info.ID), SourceLabel: name,
				VisionInput: string(model.Capabilities.Vision.State), FunctionTools: string(model.Capabilities.Tools.Function),
				CustomTools: string(model.Capabilities.Tools.Custom), InstanceID: string(info.ID), AdapterName: info.AdapterName,
			}
			if targetErr != nil {
				choice.Disabled = true
				choice.DisabledReason = "本地模型网关暂不可用"
			}
			choices = append(choices, choice)
		}
	}
	return choices
}

func (k *Kernel) managedModelLayer(ctx context.Context, selection ModelSelection) (map[string]any, error) {
	if k.cfg.ManagedProviders == nil {
		return nil, errors.New("cdx 管理的模型网关不可用")
	}
	instance := mg.InstanceID(strings.TrimPrefix(selection.Source, modelSourceManagedPrefix))
	if instance == "" {
		return nil, fmt.Errorf("未知模型来源：%q", selection.Source)
	}
	target, err := k.cfg.ManagedProviders.Target(instance)
	if err != nil {
		return nil, fmt.Errorf("模型来源 %q 不可用", selection.Source)
	}
	if selection.Provider != target.ProviderID {
		return nil, fmt.Errorf("模型来源 %q 的 provider 不匹配", selection.Source)
	}
	if !localGatewayURL(target.BaseURL) {
		return nil, fmt.Errorf("模型来源 %q 没有指向本机模型网关", selection.Source)
	}
	providerName := string(instance)
	for _, info := range k.cfg.ManagedProviders.Instances() {
		if info.ID == instance && strings.TrimSpace(info.DisplayName) != "" {
			providerName = strings.TrimSpace(info.DisplayName)
			break
		}
	}
	catalog := k.cfg.ManagedProviders.Catalog(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for _, issue := range catalog.Issues {
		if issue.Instance == instance {
			return nil, fmt.Errorf("模型来源 %q 不可用：%s", selection.Source, managedFailureReason(issue.Err))
		}
	}
	models := make([]mg.Model, 0)
	found := false
	for _, model := range catalog.Models {
		if model.Key.Instance != instance {
			continue
		}
		models = append(models, model)
		if string(model.Key.Model) == selection.Model {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("模型 %q 不在模型来源 %q 的目录中", selection.Model, selection.Source)
	}
	catalogPath, err := k.writeManagedCatalog(target.ProviderID, models)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"model":              selection.Model,
		"model_provider":     target.ProviderID,
		"model_catalog_json": catalogPath,
		"web_search":         "disabled",
		"model_providers": map[string]any{target.ProviderID: map[string]any{
			"name": providerName, "base_url": target.BaseURL, "wire_api": "responses", "env_key": target.EnvKey,
		}},
	}, nil
}

func localGatewayURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil {
		return false
	}
	host := parsed.Hostname()
	return host == "127.0.0.1" || host == "::1"
}

func managedFailureReason(err error) string {
	switch {
	case errors.Is(err, mg.ErrAuthentication):
		return "账号凭据不可用"
	case errors.Is(err, mg.ErrUnsupported):
		return "当前模型来源协议不可用"
	default:
		return "模型目录暂不可用"
	}
}

func (k *Kernel) writeManagedCatalog(providerID string, models []mg.Model) (string, error) {
	if strings.TrimSpace(k.cfg.StateDir) == "" {
		return "", errors.New("模型网关目录不可写")
	}
	dir := filepath.Join(k.cfg.StateDir, "modelgw")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errors.New("模型网关目录不可写")
	}
	raw, err := codexcatalog.Build(models)
	if err != nil {
		return "", errors.New("模型目录无法生成")
	}
	sum := sha256.Sum256([]byte(providerID))
	path := filepath.Join(dir, "catalog-"+hex.EncodeToString(sum[:8])+".json")
	temp, err := os.CreateTemp(dir, ".catalog-*.tmp")
	if err != nil {
		return "", errors.New("模型网关目录不可写")
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err == nil {
		_, err = temp.Write(raw)
	}
	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", errors.New("模型网关目录不可写")
	}
	if err := os.Rename(tempPath, path); err != nil {
		return "", errors.New("模型网关目录不可写")
	}
	return path, nil
}
