# syntax=docker/dockerfile:1
# The staff app image: Next.js standalone output under basePath /admin, behind Envoy's /admin route (the same origin as
# the storefront; /admin/api/* goes to the gateway's staff-api, never here). Build from the repo root:
#   docker build -f apps/admin/Dockerfile -t nhabe/admin:dev .
# It holds no secret and calls no service from the server: the browser talks to /admin/api on its own origin.

FROM node:22-alpine AS build
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
WORKDIR /repo/apps/admin
# The lockfile first: the install layer is reused until a dependency changes.
COPY apps/admin/package.json apps/admin/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY apps/admin ./
ENV NEXT_TELEMETRY_DISABLED=1
RUN pnpm build

FROM node:22-alpine AS run
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
WORKDIR /app
COPY --from=build --chown=node:node /repo/apps/admin/.next/standalone ./
COPY --from=build --chown=node:node /repo/apps/admin/.next/static ./.next/static
USER node
EXPOSE 3000
CMD ["node", "server.js"]
