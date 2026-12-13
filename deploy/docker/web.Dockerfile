# syntax=docker/dockerfile:1.7
# The build output is platform-independent JavaScript (the console does not use next/image,
# so no native module runs in production), so the build stage runs once on the build host's
# platform and only the runtime stage is per-architecture. Debian 13 (glibc) matches the
# distroless runtime below; the Debian 12 distroless images are no longer rebuilt, so they
# fell behind on glibc and OpenSSL security fixes (caught by the image scan in CI).
FROM --platform=$BUILDPLATFORM node:26-trixie-slim AS build
WORKDIR /repo
COPY docs/api/openapi.yaml docs/api/openapi.yaml
COPY apps/web/package.json apps/web/pnpm-lock.yaml apps/web/pnpm-workspace.yaml apps/web/
# Install exactly the pnpm pinned by package.json's "packageManager" field.
RUN npm install -g "$(node -p "require('./apps/web/package.json').packageManager")" \
 && cd apps/web && pnpm install --frozen-lockfile
COPY apps/web apps/web
ARG API_ORIGIN=http://api:8080
ENV NEXT_OUTPUT=standalone API_ORIGIN=${API_ORIGIN} NEXT_TELEMETRY_DISABLED=1
RUN cd apps/web && pnpm build

FROM gcr.io/distroless/nodejs24-debian13:nonroot
WORKDIR /app
COPY --from=build /repo/apps/web/.next/standalone ./
COPY --from=build /repo/apps/web/.next/static ./.next/static
COPY --from=build /repo/apps/web/public ./public
ENV PORT=3000 HOSTNAME=0.0.0.0 NODE_ENV=production
EXPOSE 3000
CMD ["server.js"]
