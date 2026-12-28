FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY main.go .
RUN go mod init bench-app && CGO_ENABLED=0 go build -o /bench-app .

FROM scratch
COPY --from=build /bench-app /bench-app
EXPOSE 8080
ENTRYPOINT ["/bench-app"]
