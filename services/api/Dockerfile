# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Multi-stage build. The final image is distroless: no shell, no package
# manager, no libc — nothing for an attacker to pivot with.

FROM golang:1.27-alpine AS build

WORKDIR /src

# Dependencies first so a source-only change does not re-download modules.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w -X github.com/fitos-app/fitos/services/api/internal/httpapi.Version=${VERSION}" \
      -o /out/fitos-api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w" \
      -o /out/fitos-worker ./cmd/worker

# A throwaway user/dir for the non-root runtime.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/fitos-api /fitos-api
COPY --from=build /out/fitos-worker /fitos-worker

USER nonroot:nonroot
EXPOSE 8080

# The worker service overrides the entrypoint with /fitos-worker.
ENTRYPOINT ["/fitos-api"]
