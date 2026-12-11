FROM node:24.22.2-alpine AS build
ENV CI=true
WORKDIR /workspace
RUN corepack enable
COPY packages/ai-interaction-card-contract ./packages/ai-interaction-card-contract
COPY luna-agent/package.json luna-agent/pnpm-lock.yaml luna-agent/pnpm-workspace.yaml ./luna-agent/
WORKDIR /workspace/luna-agent
RUN pnpm install --frozen-lockfile
WORKDIR /workspace
ARG OUTLINE_DOCS_SHARE_URL=https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f
ENV OUTLINE_DOCS_SHARE_URL=${OUTLINE_DOCS_SHARE_URL}
COPY scripts/fetch-outline-docs.mjs ./scripts/fetch-outline-docs.mjs
COPY luna-agent/ ./luna-agent/
COPY skills/luna-devops/references ./skills/luna-devops/references
WORKDIR /workspace/luna-agent
RUN pnpm build && pnpm prune --prod

FROM node:24.22.2-alpine AS runtime
ENV NODE_ENV=production
WORKDIR /app
RUN addgroup -S -g 10001 luna && adduser -S -D -H -u 10001 -G luna luna \
  && mkdir -p /tmp/luna-agent && chown -R luna:luna /app /tmp/luna-agent
COPY --from=build --chown=luna:luna /workspace/luna-agent/package.json ./package.json
COPY --from=build --chown=luna:luna /workspace/luna-agent/node_modules ./node_modules
COPY --from=build --chown=luna:luna /workspace/luna-agent/dist ./dist
COPY --from=build --chown=luna:luna /workspace/skills/luna-devops/references ./skills/luna-devops/references
COPY --from=build --chown=luna:luna /workspace/luna-agent/knowledge ./knowledge
USER 10001:10001
EXPOSE 8091
CMD ["node", "dist/index.js"]
