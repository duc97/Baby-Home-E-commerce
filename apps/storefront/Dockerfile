# syntax=docker/dockerfile:1
# The storefront image (frontend K1): Next.js standalone output, after the official with-docker example.
# Build from the repo root: @nhabe/api-client (packages/api-client) is linked TypeScript source.
#   docker build -f apps/storefront/Dockerfile -t nhabe/storefront:dev .
# Runtime env: GATEWAY_URL, SITE_URL, STOREFRONT_EDGE_SECRET_FILE (lib/api/gateway.ts, lib/site.ts).

FROM node:22.23.1-alpine3.24 AS build
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
WORKDIR /repo
# Lockfiles first: the install layer is reused until a dependency changes.
COPY packages/api-client/package.json packages/api-client/pnpm-lock.yaml packages/api-client/
COPY apps/storefront/package.json apps/storefront/pnpm-lock.yaml apps/storefront/
# api-client's own modules only for the type-only import its generated code makes. The pnpm store is a BuildKit
# cache, not a layer: a dependency change fetches only what is new.
RUN --mount=type=cache,id=pnpm-store,target=/pnpm-store \
    cd packages/api-client && pnpm install --frozen-lockfile --store-dir /pnpm-store \
 && cd ../../apps/storefront && pnpm install --frozen-lockfile --store-dir /pnpm-store
COPY packages/api-client packages/api-client
COPY apps/storefront apps/storefront
ENV NEXT_TELEMETRY_DISABLED=1
# Inlined into the browser bundle at build time, so it must be given here, not at run time.
ARG NEXT_PUBLIC_TURNSTILE_SITE_KEY=
ENV NEXT_PUBLIC_TURNSTILE_SITE_KEY=$NEXT_PUBLIC_TURNSTILE_SITE_KEY
# Next's build cache outlives the build, so a small change recompiles little.
RUN --mount=type=cache,id=storefront-next,target=/repo/apps/storefront/.next/cache cd apps/storefront && pnpm build

# Only the node binary on bare Alpine of the same release (same musl, so the same speed): no npm, yarn or corepack,
# which the server never runs and which carry most of the base image's CVEs.
FROM alpine:3.24 AS run
RUN apk add --no-cache libstdc++ && addgroup -g 1000 node && adduser -D -H -u 1000 -G node node
COPY --from=build /usr/local/bin/node /usr/local/bin/node
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
WORKDIR /app
# Traced from the repo root (next.config.ts outputFileTracingRoot), so the server sits under apps/storefront.
COPY --from=build --chown=node:node /repo/apps/storefront/.next/standalone ./
COPY --from=build --chown=node:node /repo/apps/storefront/.next/static ./apps/storefront/.next/static
COPY --from=build --chown=node:node /repo/apps/storefront/public ./apps/storefront/public
USER node
EXPOSE 3000
CMD ["node", "apps/storefront/server.js"]
