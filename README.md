# InferenceMesh - Kubernetes-Native AI Inference Gateway

**A Go-based AI inference gateway and control-plane prototype** designed to provide a unified interface for AI model inference, provider abstraction, request lifecycle management, streaming responses, and operational observability.

InferenceMesh explores platform engineering patterns required to operate AI inference workloads reliably, including:

- Provider abstraction and model routing.
- Synchronous and streaming inference.
- Request timeouts and cancellation propagation.
- Prometheus metrics and observability.
- Container hardening and runtime security.
- Kubernetes deployment and Helm packaging.
- CI/CD automation and container image publishing.
- Configuration and secret management.

The project is being developed as a practical implementation of cloud-native platform engineering concepts.

---

## 1. Architecture overview

```mermaid
flowchart TD
    Client[API Client] --> Service[Kubernetes Service]
    Service --> Gateway[InferenceMesh Gateway]

    Gateway --> Middleware[HTTP Middleware]
    Middleware --> API[Chat Completions API]

    API --> Router[Inference Router]
    Router --> Registry[Model Registry]
    Registry --> Provider[Provider Interface]

    Provider --> Adapter[KodeKloud Provider Adapter]
    Adapter --> Upstream[Upstream LLM API]

    Gateway --> Metrics[Prometheus Metrics]
    Metrics --> Scraper[Prometheus Scraping]

    subgraph Kubernetes Cluster
      Service
      Deployment[Gateway Deployment]
      Secret[Kubernetes Secret]
      Deployment --> Gateway
      Deployment --> Secret
    end
```

### High-level components

| Component | Responsibility |
|---|---|
| HTTP Gateway | Exposes inference and operational endpoints |
| HTTP Middleware | Handles request lifecycle concerns and instrumentation |
| API Layer | Validates and processes chat completion requests |
| Inference Router | Coordinates inference execution |
| Model Registry | Maps logical model identifiers to provider implementations |
| Provider Interface | Defines a common contract for inference providers |
| KodeKloud Adapter | Implements provider-specific communication |
| Metrics Package | Exposes Prometheus application and inference metrics |
| Helm Chart | Packages the application for Kubernetes deployment |

### Request lifecycle

1. A client sends a request to `/v1/chat/completions`.
2. The HTTP gateway receives the request.
3. Middleware handles request instrumentation and request lifecycle concerns.
4. The API layer validates the incoming request.
5. The inference router resolves the requested logical model.
6. The model registry identifies the provider and provider-specific model.
7. The provider adapter translates the internal request into the upstream provider request.
8. The upstream inference response is returned through the gateway.
9. The gateway records inference metrics and completes the HTTP response.

The architecture separates the API contract from provider-specific implementation details.

---

## 2. Provider abstraction and model routing

InferenceMesh uses an abstraction layer to decouple the inference gateway from individual AI providers.

The provider interface defines the contract for synchronous inference.

```go
type Provider interface {
    Name() string
    Generate(
        ctx context.Context,
        request GenerateRequest,
    ) (GenerateResponse, error)
}
```

Streaming-capable providers implement an additional interface.

```go
type StreamingProvider interface {
    Stream(
        ctx context.Context,
        request GenerateRequest,
        handler StreamHandler,
    ) error
}
```

### Why use provider abstraction?

Without an abstraction, the HTTP API and routing logic would become tightly coupled to provider-specific SDKs, authentication, request formats, and error responses.

The provider interface establishes a boundary between:

- Gateway-level inference orchestration.
- Provider-specific request translation.
- Provider-specific authentication.
- Provider-specific response handling.
- Provider-specific error classification.

This makes it possible to introduce additional providers without rewriting the HTTP API.

### Current provider integration

The currently integrated provider is KodeKloud.

| Logical model | Provider-specific model |
|---|---|
| `kodekloud-gpt` | `gpt-5.4` |

The logical model identifier is resolved through the model registry before the provider adapter executes the inference request.

---

## 3. Synchronous and streaming inference

InferenceMesh supports two inference execution modes.

### Synchronous inference

The client submits a request and waits for the completed inference response.

The gateway:

1. Validates the request.
2. Resolves the model.
3. Invokes the provider.
4. Waits for the provider response.
5. Returns the normalized response.

### Streaming inference

Streaming is implemented using Server-Sent Events (SSE).

Instead of waiting for the complete model response, the gateway forwards generated content incrementally.

Successful streams terminate with:

```text
data: [DONE]
```

### Streaming error handling

There is an important distinction between errors occurring before and after response headers have been committed.

- Before headers are committed, the gateway can return a conventional HTTP error response.
- After streaming begins, the HTTP response cannot be replaced with a new status code. Errors must be communicated through the SSE stream.

This distinction is important when designing reliable streaming APIs.

### Context propagation and cancellation

The gateway propagates Go contexts through the inference execution path.

This supports:

- Request deadlines.
- Inference timeouts.
- Client-disconnect cancellation.
- Cancellation propagation to provider operations.

The default inference timeout is 90 seconds.

The objective is to avoid unnecessarily consuming resources when a client has disconnected or an inference operation has exceeded its allowed execution time.

---

## 4. Error handling and normalization

Provider-specific errors are translated into a consistent gateway-level error model.

This prevents upstream provider implementation details from leaking directly into the client-facing API.

| Error category | HTTP status |
|---|---:|
| Invalid request | 400 |
| Model not found or disabled | 404 |
| Timeout | 504 |
| Provider unavailable | 503 |
| Unsupported operation | 501 |
| Provider authentication failure | 502 |
| Rate limit | 429 |
| Other provider errors | 502 |

Raw upstream error response bodies are sanitized rather than exposed directly to clients.

The gateway distinguishes authentication failures, rate limiting, timeouts, and provider availability problems to provide predictable API behavior.

---

## 5. Prometheus observability

InferenceMesh integrates the Prometheus Go client to expose application-level and inference-level metrics.

The metrics endpoint is:

```text
GET /metrics
```

### Implemented metrics

| Metric | Description |
|---|---|
| `inference_mesh_http_requests_total` | Total HTTP requests |
| `inference_mesh_http_request_duration_seconds` | HTTP request duration |
| `inference_mesh_http_requests_in_flight` | Number of active HTTP requests |
| `inference_mesh_inference_requests_total` | Total inference requests |
| `inference_mesh_inference_request_duration_seconds` | Inference request duration |
| `inference_mesh_inference_requests_in_flight` | Number of active inference requests |
| `inference_mesh_inference_timeouts_total` | Total inference timeouts |

### Label design and cardinality

Metric labels are deliberately bounded.

HTTP route labels are restricted to known routes, including:

- `/healthz`
- `/readyz`
- `/metrics`
- `/v1/chat/completions`
- `unmatched`

Inference modes and statuses also use bounded values.

The implementation avoids high-cardinality labels such as:

- User prompts.
- Request IDs.
- Arbitrary model identifiers.
- Raw provider error messages.

This prevents unbounded time-series growth caused by dynamically generated label values.

### Avoiding self-instrumentation

The `/metrics` endpoint is excluded from HTTP request self-instrumentation.

This prevents Prometheus scrape traffic from continuously increasing the application's own HTTP request counters.

### Kubernetes scrape annotations

The Helm chart supports configurable Prometheus scrape annotations.

```yaml
metrics:
  enabled: true
  path: /metrics
  port: 8080
```

These annotations allow a compatible Prometheus discovery configuration to identify the gateway's metrics endpoint.

The Helm chart configures the scrape metadata; it does not install or configure a Prometheus server.

---

## 6. Technology stack

| Area | Technology |
|---|---|
| Programming language | Go |
| HTTP server | Go HTTP server |
| Provider integration | KodeKloud adapter |
| API | Chat Completions API |
| Streaming | Server-Sent Events |
| Observability | Prometheus Go client |
| Containerization | Docker-compatible container tooling |
| Container runtime image | Distroless Static Debian 12 |
| Orchestration | Kubernetes |
| Packaging | Helm |
| Local Kubernetes | Kind |
| CI/CD | GitHub Actions |
| Container registry | GitHub Container Registry |
| Container security scanning | Trivy |
| Version control | Git and GitHub |

---

## 7. Local development

### Prerequisites

- Go.
- Git.
- Docker-compatible container tooling.
- `kubectl`.
- Helm.
- Kind for local Kubernetes deployment.
- GitHub CLI for pull-request workflows.

### Configure environment variables

The gateway requires a KodeKloud API credential.

PowerShell:

```powershell
$env:KODEKLOUD_API_KEY = "<your-api-key>"
```

The credential must not be committed to the repository.

### Start the gateway

```powershell
go run ./cmd/gateway
```

The default HTTP port is `8080`.

### Run tests

```powershell
go test ./...
```

### Run race-enabled tests

```powershell
go test -race ./...
```

### Run static analysis

```powershell
go vet ./...
```

### Validate formatting

```powershell
gofmt -l .
```

---

## 8. API reference

### Endpoints

| Method | Endpoint | Description |
|---|---|---|
| GET | `/healthz` | Liveness check |
| GET | `/readyz` | Readiness check |
| GET | `/metrics` | Prometheus metrics |
| POST | `/v1/chat/completions` | Synchronous or streaming inference |

The request body is limited to 1 MiB.

### Example request

```json
{
  "model": "kodekloud-gpt",
  "messages": [
    {
      "role": "user",
      "content": "Explain Kubernetes readiness probes."
    }
  ],
  "max_tokens": 500,
  "temperature": 0.7,
  "stream": false
}
```

### Streaming request

Set `stream` to `true` to receive an SSE response.

The gateway streams provider-generated content incrementally and uses `[DONE]` as the successful completion marker.

### Operational endpoints

```powershell
Invoke-RestMethod http://localhost:8080/healthz
Invoke-RestMethod http://localhost:8080/readyz
Invoke-RestMethod http://localhost:8080/metrics
```

The readiness endpoint currently checks application readiness and does not perform an upstream provider connectivity check.

---

## 9. Containerization and runtime security

InferenceMesh uses a multi-stage Docker build.

The build stage compiles the Go application, while the runtime stage contains only the components needed to execute the compiled binary.

The runtime image is:

```dockerfile
gcr.io/distroless/static-debian12:nonroot
```

### Why Distroless?

The production runtime uses a Distroless image rather than a general-purpose Alpine or Debian slim image.

The main reasons are:

- Reduced runtime attack surface.
- No general-purpose shell.
- No package manager.
- Fewer unnecessary operating-system utilities.
- Non-root runtime identity.
- Suitable for statically linked Go binaries.

### Static Go binary assumptions

The build uses CGO disabled, allowing the application to produce a statically linked Go binary for this runtime configuration.

This is important because the Distroless static image does not provide the conventional shared-library environment expected by dynamically linked applications.

### Security and operational trade-offs

Distroless reduces unnecessary runtime components but also limits interactive debugging.

For example, operators cannot depend on tools such as `sh`, `bash`, `curl`, or package managers being available inside the application container.

Debugging therefore relies on:

- Application logs.
- Kubernetes events.
- Metrics.
- External diagnostic containers.
- Ephemeral debugging workflows.

A more feature-rich runtime may be appropriate when an application genuinely requires additional runtime libraries or operational tooling.

---

## 10. Kubernetes deployment

InferenceMesh includes Kubernetes deployment manifests and a Helm chart.

Chart location:

```text
deployments/helm/inference-mesh
```

### Deployment characteristics

- Two replicas by default.
- ClusterIP Service.
- Container port 8080.
- Service port 80 mapped to target port 8080.
- Liveness and readiness probes.
- Configurable resource requests and limits.
- PodDisruptionBudget with `minAvailable: 1`.
- Configurable Prometheus scrape annotations.
- Existing Kubernetes Secret integration.

### Security context

The Deployment includes container security controls:

- Non-root execution.
- Read-only root filesystem.
- No privilege escalation.
- Dropped Linux capabilities.
- RuntimeDefault seccomp profile.

These settings reduce unnecessary privileges and limit the writable filesystem surface.

### Kubernetes Secret management

The provider credential is supplied using an existing Kubernetes Secret.

Example chart values:

```yaml
secrets:
  existingSecret: inference-mesh-secrets
  kodekloudApiKey: KODEKLOUD_API_KEY
```

The Deployment consumes the value using `secretKeyRef`.

This avoids embedding the provider credential directly in the Deployment manifest.

### Create namespace

```powershell
kubectl create namespace inference-mesh-helm
```

### Create Secret

```powershell
kubectl create secret generic inference-mesh-secrets `
  --namespace inference-mesh-helm `
  --from-literal=KODEKLOUD_API_KEY="<your-api-key>"
```

### Deploy using Helm

```powershell
helm upgrade --install inference-mesh `
  deployments/helm/inference-mesh `
  --namespace inference-mesh-helm `
  --set image.tag=<immutable-image-tag>
```

### Verify deployment

```powershell
kubectl get pods -n inference-mesh-helm
kubectl get svc -n inference-mesh-helm

kubectl rollout status deployment/inference-mesh-inference-mesh `
  -n inference-mesh-helm
```

### Port-forward

```powershell
kubectl port-forward `
  -n inference-mesh-helm `
  svc/inference-mesh-inference-mesh 8080:80
```

The gateway can then be accessed through `http://localhost:8080`.

---

## 11. CI/CD and release engineering

GitHub Actions automates validation, container building, scanning, and image publishing.

### CI workflow

File:

```text
.github/workflows/ci.yaml
```

Responsibilities include:

- Go formatting validation.
- Dependency download.
- Static analysis using `go vet`.
- Unit tests.
- Race-enabled tests.
- Application build.

### Container CI workflow

File:

```text
.github/workflows/container-ci.yaml
```

Responsibilities include:

- Container image build.
- Trivy vulnerability scanning.
- GHCR publishing.
- Commit-based image tagging.
- Latest image tagging on the release branch.

### Release PR workflow

File:

```text
.github/workflows/release-pr.yaml
```

Automates the release pull-request workflow from `dev` to `main`.

### Branch strategy

```mermaid
flowchart TD
    Feature[Feature Branch] --> PR1[Pull Request]
    PR1 --> Dev[dev Integration Branch]
    Dev --> Release[Release Pull Request]
    Release --> Main[main Stable Branch]
    Main --> CI[Container Build and Security Scan]
    CI --> GHCR[Publish to GHCR]
```

Development changes are integrated through pull requests rather than direct pushes to the stable branch.

The intended workflow is:

1. Create a feature branch.
2. Implement and validate the change.
3. Open a pull request into `dev`.
4. Merge after validation.
5. Promote through a release pull request.
6. Build, scan, and publish the release container image.

---

## 12. Development challenges and resolved issues

The following issues were encountered during the development and deployment of InferenceMesh. Each was investigated and resolved.

This section documents practical troubleshooting across the development environment, shell tooling, provider integration, error handling, and Kubernetes deployment.

### Issue 1: Missing GCC compiler for race-enabled Go tests

**Observed problem**

Running:

```powershell
go test -race ./...
```

resulted in an error indicating that the C compiler `gcc` could not be found.

**Root cause**

Go's race detector requires CGO support and an available C compiler. The Windows development environment did not initially have the required compiler configured.

**Resolution**

Installed LLVM-MinGW with the UCRT toolchain and configured the compiler environment.

**Engineering takeaway**

Build and test tooling can have environment-specific dependencies. A successful standard Go build does not automatically imply that race-enabled tests will work.

### Issue 2: GitHub CLI unavailable

**Observed problem**

```text
gh : The term 'gh' is not recognized
```

**Root cause**

GitHub CLI was not installed or available through the system PATH.

**Resolution**

Installed GitHub CLI and used it for pull-request operations.

**Engineering takeaway**

Command-line tooling and developer environment prerequisites should be explicitly documented.

### Issue 3: Bash command syntax incompatible with PowerShell

**Observed problem**

Multiline GitHub CLI commands failed with errors such as:

```text
MissingExpressionAfterOperator
```

**Root cause**

Bash-style backslash line continuations were being used in PowerShell.

**Resolution**

Converted commands to PowerShell-compatible syntax using backticks or single-line commands.

**Engineering takeaway**

Shell syntax is not portable across environments. Automation and operational documentation should clearly identify the intended shell.

### Issue 4: Multiline container commands failed

**Observed problem**

Multiline `docker run` commands produced shell syntax errors.

**Root cause**

The command used line-continuation syntax incompatible with PowerShell.

**Resolution**

Reformatted the command using PowerShell-compatible line continuation.

**Engineering takeaway**

Development instructions must account for the actual execution environment rather than assuming Bash.

### Issue 5: KodeKloud upstream API returned HTTP 403

**Observed problem**

Inference requests returned HTTP 403 from the upstream KodeKloud API.

**Root cause**

An upstream authorization/access issue prevented successful provider requests.

This was an external provider access issue rather than a defect in the gateway's HTTP routing implementation.

**Resolution**

Resolved the upstream access issue and verified successful inference communication.

**Engineering takeaway**

When troubleshooting distributed integrations, distinguish between gateway failures, network failures, and upstream authorization failures.

### Issue 6: Raw upstream provider errors needed sanitization

**Observed problem**

Raw upstream provider error bodies could expose implementation-specific details to API clients.

**Root cause**

Provider errors needed a consistent classification and sanitization boundary before being returned by the gateway.

**Resolution**

Introduced normalized provider error handling and sanitized upstream error bodies.

Errors are classified into categories such as:

- Invalid request.
- Authentication failure.
- Rate limiting.
- Provider unavailable.
- Timeout.
- Unsupported operation.

**Engineering takeaway**

An API gateway should provide a stable error contract and avoid leaking sensitive or implementation-specific upstream information.

### Issue 7: Kubernetes Deployment rollout blocked by missing API key

**Observed problem**

The Helm deployment initially failed to bring up both application replicas.

Pod logs showed:

```json
{
  "level": "ERROR",
  "msg": "configuration error",
  "error": "KODEKLOUD_API_KEY is required"
}
```

**Root cause**

The Helm Deployment did not inject the required `KODEKLOUD_API_KEY` environment variable.

The application correctly rejected startup because its mandatory provider configuration was missing.

**Resolution**

Created a Kubernetes Secret:

```text
inference-mesh-secrets
```

Updated Helm values to reference the existing Secret:

```yaml
secrets:
  existingSecret: inference-mesh-secrets
  kodekloudApiKey: KODEKLOUD_API_KEY
```

Updated the Deployment to inject the value through:

```yaml
- name: KODEKLOUD_API_KEY
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.existingSecret }}
      key: {{ .Values.secrets.kodekloudApiKey }}
```

Re-applied the Helm release and verified that both replicas reached the `Running` state.

**Engineering takeaway**

Kubernetes configuration, application startup requirements, and Helm templates must be consistent. A healthy container image does not guarantee a healthy deployment if mandatory runtime configuration is missing.

### Troubleshooting summary

| Area | Challenge | Resolution |
|---|---|---|
| Go toolchain | Missing GCC for race tests | Configured LLVM-MinGW |
| Developer tooling | GitHub CLI unavailable | Installed and configured GitHub CLI |
| Shell environment | Bash syntax in PowerShell | Adapted commands to PowerShell |
| Container tooling | Multiline command syntax | Corrected PowerShell formatting |
| Provider integration | Upstream HTTP 403 | Resolved provider access issue |
| API reliability | Raw upstream errors | Added sanitization and normalization |
| Kubernetes | Missing provider credential | Added Kubernetes Secret reference |

**Outcome:** All seven documented issues were resolved during development. The troubleshooting work covered local development dependencies, command execution, upstream integration, API reliability, and Kubernetes configuration.

---

## 13. Security considerations

Security controls are applied at multiple layers.

### Application layer

- Request validation.
- Request body size limitation.
- Context deadlines.
- Provider error sanitization.
- Bounded metric labels.

### Container layer

- Multi-stage build.
- Minimal Distroless runtime.
- Non-root runtime identity.
- Static Go binary assumptions.
- Reduced runtime attack surface.

### Kubernetes layer

- Non-root container execution.
- Read-only root filesystem.
- Dropped capabilities.
- No privilege escalation.
- RuntimeDefault seccomp profile.
- Provider credential injection through Kubernetes Secret references.

### Secret management considerations

Kubernetes Secret references avoid embedding credentials in application manifests. However, Kubernetes Secrets are not automatically encrypted at rest in every cluster configuration.

Production environments should additionally consider:

- Encryption at rest.
- RBAC restrictions.
- External secret management.
- Credential rotation.
- Audit logging.

The current gateway also does not implement client-facing authentication. This remains an important boundary of the prototype.

---

## 14. Current implementation scope and limitations

The current implementation should be understood within its actual scope.

| Capability | Current status |
|---|---|
| Go HTTP inference gateway | Implemented |
| Provider abstraction | Implemented |
| Model registry | Implemented |
| KodeKloud provider integration | Implemented |
| Synchronous inference | Implemented |
| SSE streaming | Implemented |
| Context cancellation and timeouts | Implemented |
| Provider error normalization | Implemented |
| Prometheus application metrics | Implemented |
| Helm deployment | Implemented |
| Kubernetes Secret reference | Implemented |
| Prometheus scrape annotations | Implemented |
| GitHub Actions CI/CD | Implemented |
| GHCR container publishing | Implemented |
| Trivy container scanning | Implemented |
| Multiple live provider integrations | Not implemented |
| HPA autoscaling | Not implemented |
| Client-facing authentication | Not implemented |
| Multi-tenant isolation | Not implemented |
| Upstream connectivity readiness check | Not implemented |
| Prometheus server installation | Not included in Helm chart |

The distinction between an implemented capability and an architectural extension point is intentional.

For example, the provider interface supports future provider integrations, but only KodeKloud is currently integrated.

---

## 15. Repository structure

```text
inference-mesh/
├── .github/
│   └── workflows/
│       ├── ci.yaml
│       ├── container-ci.yaml
│       └── release-pr.yaml
├── api/
├── cmd/
│   └── gateway/
├── deployments/
│   ├── docker/
│   ├── helm/
│   │   └── inference-mesh/
│   │       ├── templates/
│   │       ├── Chart.yaml
│   │       └── values.yaml
│   └── kubernetes/
│       ├── kind-config.yaml
│       └── base/
├── docs/
│   └── adr/
├── internal/
│   ├── config/
│   ├── httpapi/
│   ├── metrics/
│   ├── middleware/
│   ├── model/
│   ├── provider/
│   │   ├── kodekloud/
│   │   └── mock/
│   ├── router/
│   └── tenant/
├── monitoring/
├── tests/
├── Dockerfile
├── go.mod
├── go.sum
└── README.md
```

---

## 16. Engineering objectives and future direction

InferenceMesh is intended to demonstrate the engineering principles involved in operating an AI inference platform.

Key engineering objectives include:

1. Designing extensible provider abstractions.
2. Building reliable synchronous and streaming APIs.
3. Managing request lifecycles and cancellation.
4. Implementing bounded-cardinality observability.
5. Building minimal and secure container images.
6. Deploying services through Kubernetes and Helm.
7. Managing application configuration and credentials.
8. Automating CI/CD and container security validation.
9. Troubleshooting deployment and integration failures.
10. Documenting engineering decisions and operational limitations.

Potential future enhancements include:

- Additional inference provider adapters.
- Client-facing authentication and authorization.
- Multi-tenant request isolation.
- Horizontal Pod Autoscaling.
- Improved upstream-aware readiness checks.
- Distributed tracing.
- Prometheus dashboards and alerting.
- Advanced traffic management and provider failover.

These are future enhancements, not claims about the current implementation.

---

## 17. Project objective

InferenceMesh is an evolving cloud-native AI inference gateway built to demonstrate practical platform engineering capabilities.

The project combines Go application development, API design, provider abstraction, streaming workloads, observability, container security, Kubernetes deployment, Helm, and automated delivery pipelines.

The emphasis is on understanding the engineering decisions behind a platform, validating the implementation, and being able to explain its architecture, trade-offs, operational behavior, and failure-handling mechanisms.