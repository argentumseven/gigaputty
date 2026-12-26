package store

import "github.com/argentumseven/gigaputty/internal/model"

// harnesses are selected by hand. The same model can run in several CLIs
// with entirely different ways of controlling the conversation.
func harnesses() []model.ButtonBar {
	// Use the normal macro path, including production confirmation. Never
	// forward these commands to a broadcast group.
	run := func(label, command, tip string) model.Button {
		return model.Button{Label: label, Action: "send", Value: command + `\r`, Target: "single", Tooltip: tip}
	}
	// Leave arguments, file paths and potentially disruptive commands on
	// the input line. The user finishes them in the running program.
	insert := func(label, text, tip string) model.Button {
		return model.Button{Label: label, Action: "insert", Value: text, Tooltip: tip}
	}
	interrupt := model.Button{Label: "Interrupt", Action: "send", Value: `\x03`, Target: "single", Color: cChange,
		Tooltip: "Send Ctrl+C during generation. At an idle prompt this may exit the program"}

	return group("Self-hosted AI",
		bar("hermes-agent", "Hermes Agent",
			run("Status", "/status", "Show the session and current model"),
			run("Model", "/model", "Open the Hermes model picker"),
			run("Context", "/context", "Inspect context usage and compression"),
			run("Resume", "/resume", "Browse past sessions"),
			insert("New session", "/new", "Start fresh, optionally with a session name"),
			run("History", "/history", "Show this conversation"),
			run("Tools", "/tools list", "List tools available to the agent"),
			run("Skills", "/help skills", "List skill commands"),
			run("Usage", "/usage", "Check token usage"),
			insert("Compress", "/compress", "Review before compacting the conversation"),
			insert("Stop work", "/stop", "Interrupt this turn and stop this session’s background work"),
			run("Help", "/help", "List Hermes commands"),
		),
		bar("ollama-chat", "Ollama chat",
			run("Model info", "/show info", "Inspect the current model in ollama run"),
			insert("Load model", "/load ", "Add an installed model name or a saved session"),
			run("Parameters", "/show parameters", "Show model parameters"),
			insert("Set parameter", "/set parameter ", "Add a name and value, for example temperature 0.4"),
			run("Stats on", "/set verbose", "Show generation statistics"),
			run("Stats off", "/set quiet", "Hide generation statistics"),
			interrupt,
			insert("Clear chat", "/clear", "Clear the session context"),
			run("System", "/show system", "Show the system message"),
			run("Template", "/show template", "Show the model’s prompt template"),
			run("Shortcuts", "/? shortcuts", "Show Ollama key bindings"),
			run("Help", "/help", "List Ollama chat commands"),
			insert("Exit chat", "/bye", "Return to the shell"),
		),
		bar("llama-cli", "llama.cpp chat",
			run("Regenerate", "/regen", "Regenerate the last reply in llama-cli"),
			interrupt,
			insert("Read file", "/read ", "Add a text file path on the host running llama-cli"),
			insert("Image", "/image ", "Add an image path for a vision model"),
			insert("Audio", "/audio ", "Add an audio path for a supported model"),
			insert("Video", "/video ", "Add a video path for a supported model"),
			insert("Clear chat", "/clear", "Clear the chat history"),
			insert("Exit chat", "/exit", "Return to the shell"),
		),
		bar("ai-shell", "AI tools (shell)",
			insert("Hermes", "hermes", "Launch the configured Hermes Agent CLI"),
			insert("Ollama run", "ollama run ", "Add an installed model name. Ollama may download missing models"),
			insert("llama-cli", "llama-cli -m ", "Add a local GGUF model path"),
			run("Ollama list", "ollama list", "List installed Ollama models"),
			run("Ollama ps", "ollama ps", "List models loaded by Ollama"),
			insert("Ollama show", "ollama show ", "Add the model name to inspect"),
			run("LM status", "lms status", "Check LM Studio status"),
			run("LM models", "lms ls", "List downloaded LM Studio models"),
			run("LM loaded", "lms ps", "List loaded LM Studio models"),
			insert("LM load", "lms load ", "Add the LM Studio model to load"),
		),
	)
}
