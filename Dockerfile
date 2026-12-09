FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /godiff ./cmd/godiff
FROM alpine:3.21
COPY --from=build /godiff /usr/local/bin/godiff
USER 65534
ENTRYPOINT ["godiff"]
CMD ["serve", "-addr", "0.0.0.0:8080"]
