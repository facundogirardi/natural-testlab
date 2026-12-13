# ---------- 1) Front (TypeScript / React) ----------
FROM node:24-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# ---------- 2) Back (Go) ----------
FROM golang:1.27-alpine AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ntl ./cmd/ntl \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ntl-sim ./cmd/ntl-sim

# ---------- 3) Imagen final ----------
# Lleva Node porque el runner "zowe" ejecuta la Zowe CLI. Si solo vas a usar
# el runner "comando", podés sacar la instalación de @zowe/cli.
FROM node:24-slim
RUN npm install -g @zowe/cli@zowe-v3-lts --no-audit --no-fund && npm cache clean --force
COPY --from=api /out/ntl /usr/local/bin/ntl
COPY --from=api /out/ntl-sim /usr/local/bin/ntl-sim
COPY --from=web /web/dist /static
COPY ejemplos /ejemplos
RUN mkdir -p /data && chown node:node /data
USER node
ENV STATIC_DIR=/static \
    NTL_RAIZ=/data \
    NTL_SIMULADOR=/usr/local/bin/ntl-sim \
    PORT=8080 \
    HOST=0.0.0.0
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["ntl", "servir"]
