# syntax=docker/dockerfile:1.7
FROM node:24-alpine AS build
RUN corepack enable
WORKDIR /repo
COPY docs/api/openapi.yaml docs/api/openapi.yaml
COPY apps/web/package.json apps/web/pnpm-lock.yaml apps/web/pnpm-workspace.yaml apps/web/
RUN cd apps/web && pnpm install --frozen-lockfile
COPY apps/web apps/web
ARG API_ORIGIN=http://api:8080
ENV NEXT_OUTPUT=standalone API_ORIGIN=${API_ORIGIN} NEXT_TELEMETRY_DISABLED=1
RUN cd apps/web && pnpm build

FROM gcr.io/distroless/nodejs24-debian12:nonroot
WORKDIR /app
COPY --from=build /repo/apps/web/.next/standalone ./
COPY --from=build /repo/apps/web/.next/static ./.next/static
COPY --from=build /repo/apps/web/public ./public
ENV PORT=3000 HOSTNAME=0.0.0.0 NODE_ENV=production
EXPOSE 3000
CMD ["server.js"]
