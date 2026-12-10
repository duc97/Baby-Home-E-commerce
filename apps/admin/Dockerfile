# syntax=docker/dockerfile:1
# The staff app image: Next.js standalone output under basePath /admin, behind Envoy's /admin route (the same origin as
# the storefront; /admin/api/* goes to the gateway's staff-api, never here). Build from the repo root:
#   docker build -f apps/admin/Dockerfile -t nhabe/admin:dev .
# It holds no secret and calls no service from the server: the browser talks to /admin/api on its own origin.

FROM node:22.23.1-alpine3.24 AS build
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
WORKDIR /repo/apps/admin
# The lockfile first: the install layer is reused until a dependency changes. The pnpm store is a BuildKit cache,
# not a layer: a dependency change fetches only what is new.
COPY apps/admin/package.json apps/admin/pnpm-lock.yaml ./
RUN --mount=type=cache,id=pnpm-store,target=/pnpm-store pnpm install --frozen-lockfile --store-dir /pnpm-store
COPY apps/admin ./
ENV NEXT_TELEMETRY_DISABLED=1
# Next's build cache outlives the build, so a small change recompiles little.
RUN --mount=type=cache,id=admin-next,target=/repo/apps/admin/.next/cache pnpm build

# Only the node binary on bare Alpine of the same release (same musl, so the same speed): no npm, yarn or corepack,
# which the server never runs and which carry most of the base image's CVEs.
FROM alpine:3.24 AS run
RUN apk add --no-cache libstdc++ && addgroup -g 1000 node && adduser -D -H -u 1000 -G node node
COPY --from=build /usr/local/bin/node /usr/local/bin/node
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
WORKDIR /app
COPY --from=build --chown=node:node /repo/apps/admin/.next/standalone ./
COPY --from=build --chown=node:node /repo/apps/admin/.next/static ./.next/static
USER node
EXPOSE 3000
CMD ["node", "server.js"]
