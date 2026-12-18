# GLEAM ------------------------------------------------------------------------

FROM ghcr.io/gleam-lang/gleam:v1.11.0-erlang-alpine AS builder_gleam

WORKDIR /usr/src/app
COPY jst_lustre ./jst_lustre
WORKDIR /usr/src/app/jst_lustre
RUN apk add --no-cache nodejs npm
RUN gleam test
RUN gleam run -m lustre/dev build --minify --tailwind-entry=./src/styles.css --outdir=../build
RUN test -s ../build/jst_lustre.min.css && test -s ../build/jst_lustre.min.mjs

# GO ----------------------------------------------------------------------------
    
FROM golang:1.26.12-alpine AS builder_go
ENV GOPRIVATE=github.com/johan-st/scion
RUN apk add --no-cache git

WORKDIR /usr/src/app
COPY server/go.mod server/go.sum server/verify-modules.sh ./
RUN --mount=type=secret,id=netrc,target=/root/.netrc \
    go mod download && sh verify-modules.sh

# Install linting tools
# RUN go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
# RUN go install github.com/securego/gosec/v2/cmd/gosec@latest
# RUN go install honnef.co/go/tools/cmd/staticcheck@latest

# copy server code
COPY ./server .

# Run code quality checks
# RUN gosec ./... #is very picky and slow 
# RUN golangci-lint run --timeout=5m
# RUN staticcheck ./...
# RUN go vet ./...
# RUN go test -race ./... #requires cgo

# Add frontend code
COPY --from=builder_gleam /usr/src/app/build ./web/static

RUN go build -o /phos github.com/johan-st/phos/cmd/phos
RUN go build -mod=readonly -v -o /run-app .

# RUNNER ------------------------------------------------------------------------

FROM gcr.io/distroless/base-debian12 AS runner
COPY --from=builder_go /run-app /phos /usr/local/bin/
ENTRYPOINT ["run-app"]
