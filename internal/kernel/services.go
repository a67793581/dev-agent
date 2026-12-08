package kernel

// Service names are the only contract between plugins. Plugins resolve each
// other through these names rather than importing concrete packages.
const (
	ServiceLLMProvider    = "llm.provider"
	ServiceToolRegistry   = "tools.registry"
	ServiceSandboxDriver  = "sandbox.driver"
	ServiceSessionLog     = "session.log"
	ServiceContextPolicy  = "context.policy"
	ServiceLoopStrategy   = "loop.strategy"
	ServiceEvaluator      = "evaluator"
	ServiceAgent          = "agent"
	ServiceConfig         = "config"
	ServicePromptRegistry = "prompt.registry"
)

// Event topics emitted by the kernel and plugins. The event stream is the
// single source of truth for replay (see session plugin).
const (
	EventPluginLoaded    = "plugin.loaded"
	EventSessionStart    = "session.start"
	EventMessageAdded    = "message.added"
	EventLLMRequest      = "llm.request"
	EventLLMResponse     = "llm.response"
	EventToolCall        = "tool.call"
	EventToolResult      = "tool.result"
	EventContextTrimmed  = "context.trimmed"
	EventEvaluatorResult = "evaluator.result"
	EventSubAgentSpawn   = "subagent.spawn"
	EventTaskDone        = "task.done"
	EventSessionEnd      = "session.end"
)
