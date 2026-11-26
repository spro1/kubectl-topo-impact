# Static, non-root image: distroless has no shell or package manager to attack.
# Base images are pinned by digest; bump them together with the Go version in go.mod.
FROM golang:1.27.4@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY pkg ./pkg
ARG VERSION=dev
# The version comes from a git tag; refuse anything but a plain version string before it reaches the shell.
RUN case "$VERSION" in *[!A-Za-z0-9._+-]*|"") echo "invalid VERSION" >&2; exit 1;; esac && \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/kubectl-topo_impact ./cmd/kubectl-topo_impact

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/kubectl-topo_impact /kubectl-topo_impact
USER 65532:65532
ENTRYPOINT ["/kubectl-topo_impact"]
CMD ["serve", "--port", "7070"]
