FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY templates templates
COPY static static
COPY content content
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /portfolio .

# distroless/static ships CA certs (needed for Brevo and GitHub API calls) and runs as nonroot.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /portfolio /portfolio
EXPOSE 8080
ENTRYPOINT ["/portfolio"]
