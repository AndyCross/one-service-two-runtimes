# docker build --build-arg AOT=false .   framework-dependent, runs on the JIT
# docker build --build-arg AOT=true  .   Native AOT, no runtime in the image
ARG AOT=false

FROM mcr.microsoft.com/dotnet/sdk:10.0 AS build
ARG AOT
ARG TARGETARCH
RUN if [ "$AOT" = "true" ]; then \
      apt-get update && apt-get install -y --no-install-recommends clang zlib1g-dev && rm -rf /var/lib/apt/lists/*; \
    fi
WORKDIR /src
COPY Service.csproj Program.cs ./
RUN RID=linux-$( [ "$TARGETARCH" = "amd64" ] && echo x64 || echo arm64 ) \
 && if [ "$AOT" = "true" ]; then \
      dotnet publish -c Release -r $RID -p:PublishAot=true -o /out --nologo; \
    else \
      dotnet publish -c Release -r $RID --self-contained false -o /out --nologo; \
    fi \
 && dotnet --version | sed 's/^/dotnet SDK /' > /toolchain.txt

FROM mcr.microsoft.com/dotnet/aspnet:10.0 AS jit-false
COPY --from=build /out /app
COPY --from=build /toolchain.txt /toolchain.txt
ENTRYPOINT ["dotnet", "/app/service.dll"]

FROM mcr.microsoft.com/dotnet/runtime-deps:10.0 AS jit-true
COPY --from=build /out/service /app/service
COPY --from=build /toolchain.txt /toolchain.txt
ENTRYPOINT ["/app/service"]

FROM jit-${AOT}
ENV ASPNETCORE_URLS=http://0.0.0.0:8080
EXPOSE 8080
