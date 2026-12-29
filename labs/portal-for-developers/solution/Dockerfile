FROM docker.io/library/node:24-trixie-slim@sha256:fc3d17e5f2086c620cceb5410af6a7b1e44e6e3079865fbd991101784c896fe6 AS test
WORKDIR /app
COPY package.json tsconfig.json app-config.yaml app-config.production.yaml ./
COPY catalog ./catalog
COPY src ./src
RUN node --test src/portal.test.ts

FROM docker.io/library/node:24-trixie-slim@sha256:fc3d17e5f2086c620cceb5410af6a7b1e44e6e3079865fbd991101784c896fe6 AS runtime
WORKDIR /app
ENV NODE_ENV=production
COPY --from=test /app/package.json /app/app-config.yaml /app/app-config.production.yaml ./
COPY --from=test /app/catalog ./catalog
COPY --from=test /app/src ./src
EXPOSE 7007
CMD ["node", "src/server.ts"]
