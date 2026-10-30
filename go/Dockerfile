FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /service . \
 && go version > /toolchain.txt

FROM scratch
COPY --from=build /service /service
COPY --from=build /toolchain.txt /toolchain.txt
EXPOSE 8080
ENTRYPOINT ["/service"]
