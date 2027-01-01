package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yujinping/cdx/internal/appserver"
	mg "github.com/yujinping/cdx/internal/modelgw"
	"github.com/yujinping/cdx/internal/modelgw/codexcatalog"
	modelhost "github.com/yujinping/cdx/internal/modelgw/host"
)

type capturingAdapter struct {
	requests chan mg.TurnRequest
	turns    atomic.Int32
}

func (a *capturingAdapter) ListModels(_ context.Context, instance mg.InstanceID) ([]mg.Model, error) {
	model := e2eModel(instance)
	return []mg.Model{model}, nil
}

func e2eModel(instance mg.InstanceID) mg.Model {
	return mg.Model{
		Key: mg.ModelKey{Instance: instance, Model: "vision"}, DisplayName: "Vision", ContextWindow: 128000,
		Capabilities: mg.ModelCapabilities{
			Vision: mg.ImageCapability{
				State: mg.CapabilitySupported, MaxImages: 4, MaxBytesPerImage: 8 << 20, MaxTotalBytes: 16 << 20,
				MediaTypes: []string{"image/png"}, Sources: []mg.ImageSource{mg.ImageSourceData},
				Placements: []mg.ImagePlacement{mg.ImagePlacementMessage},
			},
			Tools: mg.ToolSupport{Function: mg.CapabilitySupported, Custom: mg.CapabilitySupported},
		},
	}
}

func (a *capturingAdapter) Open(_ context.Context, _ mg.InstanceID, _ mg.ModelID, request mg.TurnRequest) (mg.TurnStream, error) {
	select {
	case a.requests <- request:
	default:
	}
	if a.turns.Add(1) == 1 {
		tool, ok := findCustomTool(request, "apply_patch")
		if !ok {
			return nil, errors.New("Codex did not offer apply_patch")
		}
		patch := "*** Begin Patch\n*** Add File: gateway-created.txt\n+created by Codex tool execution\n*** End Patch\n"
		return &scriptedTurn{events: []mg.Event{
			{Kind: mg.EventToolCallStarted, ItemID: "patch", ToolCallID: "call_patch_1", Namespace: tool.Namespace, ToolName: tool.Name, ToolKind: tool.Kind},
			{Kind: mg.EventToolCallCompleted, ItemID: "patch", ToolCallID: "call_patch_1", Namespace: tool.Namespace, ToolName: tool.Name, ToolKind: tool.Kind, Arguments: patch},
			{Kind: mg.EventCompleted, FinishReason: mg.FinishToolCalls},
		}}, nil
	}
	return &scriptedTurn{events: []mg.Event{
		{Kind: mg.EventOutputStarted, ItemID: "text", OutputKind: mg.OutputText},
		{Kind: mg.EventTextDelta, ItemID: "text", Delta: "completed"},
		{Kind: mg.EventCompleted, FinishReason: mg.FinishStop},
	}}, nil
}

func findCustomTool(request mg.TurnRequest, name string) (mg.Tool, bool) {
	for _, tool := range request.Tools {
		if tool.Kind == mg.ToolCustom && tool.Name == name {
			return tool, true
		}
	}
	return mg.Tool{}, false
}

type scriptedTurn struct {
	events []mg.Event
	index  int
}

func (s *scriptedTurn) Next(context.Context) (mg.Event, error) {
	if s.events == nil {
		s.events = []mg.Event{
			{Kind: mg.EventOutputStarted, ItemID: "text", OutputKind: mg.OutputText},
			{Kind: mg.EventTextDelta, ItemID: "text", Delta: "captured"},
			{Kind: mg.EventCompleted, FinishReason: mg.FinishStop},
		}
	}
	if s.index == len(s.events) {
		return mg.Event{}, io.EOF
	}
	event := s.events[s.index]
	s.index++
	return event, nil
}

func (s *scriptedTurn) Close() error { return nil }

// This test intentionally runs the real Codex app-server. It is skipped in normal
// unit-test runs because it depends on a developer-installed Codex binary.
func TestRealCodexSendsLocalImageAndToolsToLocalGateway(t *testing.T) {
	if os.Getenv("CDX_REAL_CODEX_E2E") != "1" {
		t.Skip("set CDX_REAL_CODEX_E2E=1 to run the real Codex app-server contract test")
	}
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not installed")
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	host := modelhost.NewHost()
	adapter := &capturingAdapter{requests: make(chan mg.TurnRequest, 4)}
	if err := host.Register(modelhost.InstanceConfig{ID: "e2e", DisplayName: "CDX E2E", AdapterName: "capturing"}, adapter); err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	target, err := host.Target("e2e")
	if err != nil {
		t.Fatal(err)
	}
	catalogPath := writeRealCodexCatalog(t)
	client := appserver.New(bin, "e2e")
	client.ExtraEnv = host.Environment()
	turnCompleted := make(chan struct{}, 1)
	client.Sink = func(event any) {
		raw, _ := json.Marshal(event)
		var envelope struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(raw, &envelope) == nil && envelope.Method == "turn/completed" {
			select {
			case turnCompleted <- struct{}{}:
			default:
			}
		}
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := client.EnsureReady(ctx); err != nil {
		t.Fatalf("codex initialize: %v", err)
	}
	config := map[string]any{
		"model": "vision", "model_provider": target.ProviderID, "model_catalog_json": catalogPath,
		"web_search": "disabled",
		"model_providers": map[string]any{target.ProviderID: map[string]any{
			"name": "CDX E2E", "base_url": target.BaseURL, "wire_api": "responses", "env_key": target.EnvKey,
		}},
	}
	cwd := t.TempDir()
	raw, err := client.Call(ctx, "thread/start", map[string]any{
		"cwd": cwd, "model": "vision", "modelProvider": target.ProviderID, "config": config,
		"approvalPolicy": "never", "sandbox": "workspace-write",
	}, 20*time.Second)
	if err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &started); err != nil || started.Thread.ID == "" {
		t.Fatalf("thread/start response = %s, %v", raw, err)
	}
	imagePath := filepath.Join(t.TempDir(), "proof.png")
	writeProofPNG(t, imagePath)
	_, err = client.Call(ctx, "turn/start", map[string]any{
		"threadId": started.Thread.ID, "cwd": cwd, "model": "vision", "approvalPolicy": "never",
		"input": []any{
			map[string]any{"type": "text", "text": "Read the attached image.", "text_elements": []any{}},
			map[string]any{"type": "localImage", "path": imagePath},
		},
	}, 20*time.Second)
	if err != nil {
		t.Fatalf("turn/start: %v", err)
	}
	select {
	case first := <-adapter.requests:
		assertRealCodexTurn(t, first, imagePath)
	case <-ctx.Done():
		t.Fatal("Codex did not send the first request to the local gateway")
	}
	var second mg.TurnRequest
	select {
	case second = <-adapter.requests:
		assertRealCodexTurn(t, second, imagePath)
	case <-ctx.Done():
		t.Fatal("Codex did not send the tool result back to the local gateway")
	}
	assertRealCodexToolResult(t, second, "call_patch_1")
	created, err := os.ReadFile(filepath.Join(cwd, "gateway-created.txt"))
	if err != nil || string(created) != "created by Codex tool execution\n" {
		t.Fatalf("Codex did not execute apply_patch: %q, %v", created, err)
	}
	select {
	case <-turnCompleted:
	case <-ctx.Done():
		t.Fatal("Codex turn did not complete after the model finished")
	}
}

func assertRealCodexToolResult(t *testing.T, request mg.TurnRequest, callID string) {
	t.Helper()
	for _, item := range request.Items {
		if item.Kind == mg.ItemToolCall && item.CallID == callID && item.ToolName == "apply_patch" && item.ToolKind == mg.ToolCustom {
			for _, result := range request.Items {
				if result.Kind != mg.ItemToolResult || result.CallID != callID {
					continue
				}
				for _, part := range result.ToolOutput {
					if part.Kind == mg.ContentText && strings.TrimSpace(part.Text) != "" {
						return
					}
				}
			}
		}
	}
	t.Fatalf("Codex did not return the apply_patch result for %s: %#v", callID, request.Items)
}

func assertRealCodexTurn(t *testing.T, request mg.TurnRequest, imagePath string) {
	t.Helper()
	images := 0
	for _, item := range request.Items {
		for _, part := range item.Parts {
			if part.Kind == mg.ContentImage && part.Image != nil && len(part.Image.Data) > 0 {
				images++
			}
		}
	}
	if images != 1 {
		t.Fatalf("Codex sent %d inline images, want 1; items=%#v", images, request.Items)
	}
	if len(request.Tools) == 0 {
		t.Fatal("Codex sent no tools")
	}
	hasFunction, hasCustom := false, false
	for _, tool := range request.Tools {
		hasFunction = hasFunction || tool.Kind == mg.ToolFunction
		hasCustom = hasCustom || tool.Kind == mg.ToolCustom
	}
	if !hasFunction || !hasCustom {
		t.Fatalf("Codex tools lack kinds: function=%v custom=%v tools=%#v", hasFunction, hasCustom, request.Tools)
	}
	expected, err := os.ReadFile(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, item := range request.Items {
		for _, part := range item.Parts {
			if part.Kind == mg.ContentImage && part.Image != nil && string(part.Image.Data) == string(expected) {
				matched = true
			}
		}
	}
	if !matched {
		t.Fatal("Codex image bytes did not reach the gateway unchanged")
	}
	hasHarnessInstructions := strings.TrimSpace(request.Instructions) != ""
	for _, item := range request.Items {
		if item.Kind != mg.ItemMessage || item.Role != mg.RoleDeveloper {
			continue
		}
		for _, part := range item.Parts {
			hasHarnessInstructions = hasHarnessInstructions || strings.TrimSpace(part.Text) != ""
		}
	}
	if !hasHarnessInstructions {
		t.Fatal("Codex sent no harness instructions")
	}
}

func writeProofPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 12, G: 34, B: 56, A: 255})
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeRealCodexCatalog(t *testing.T) string {
	t.Helper()
	raw, err := codexcatalog.Build([]mg.Model{e2eModel("e2e")})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
