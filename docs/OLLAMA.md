# Running TokenGate with Ollama

TokenGate keeps its original mock backends for repeatable distributed-systems
experiments. A separate provider adapter lets the gateway use a real local
Ollama model without changing the public TokenGate API.

```text
client -> nginx -> TokenGate gateway -> provider adapter -> Ollama
```

## 1. Install and start Ollama

Install Ollama for macOS, then download a model:

```bash
ollama pull llama3.2:3b
ollama serve
```

If the Ollama desktop application is already running, do not start a second
`ollama serve` process. Confirm the model server directly:

```bash
curl http://localhost:11434/v1/models
```

## 2. Start TokenGate

Docker Desktop must be running.

```bash
make up-ollama
```

Use another installed model by setting `PROVIDER_MODEL`:

```bash
PROVIDER_MODEL=llama3.2:1b make up-ollama
```

The adapter readiness endpoint verifies access to Ollama:

```bash
curl http://localhost:9100/readyz
```

## 3. Send a real prompt through TokenGate

Streaming is the default:

```bash
curl -N http://localhost:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -H 'X-App-ID: support-bot' \
  -d '{
    "messages": [{"role": "user", "content": "Explain distributed systems in two sentences."}],
    "max_tokens": 100
  }'
```

For one JSON response instead of SSE, add `"stream": false` to the request.

## 4. Stop the stack

```bash
make down-ollama
```

The normal `make up` command remains unchanged and continues to use the mock
backends.

## Optional OpenAI-compatible provider

The adapter can target another OpenAI-compatible API by changing
`PROVIDER_BASE_URL`, `PROVIDER_MODEL`, and `PROVIDER_API_KEY`. Keep API keys in
the shell environment; never put them in source files, Compose files, or Git.
