# 베이스 이미지는 digest로 고정한다. 태그만 있는 줄은 .github/scripts/pin-base-images.sh 로 고정한다
FROM node:26.15-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS build
WORKDIR /app
# Node 25부터 corepack이 빠져 pnpm을 직접 설치한다. 버전은 기존 배포 워크플로와 같다
RUN npm install -g pnpm@11.10.0
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY . .
RUN pnpm run build && pnpm prune --prod
# ops/sms-readiness가 배포된 커밋을 확인하는 파일(기존 배포 워크플로가 만들던 것)
ARG GIT_SHA=unknown
RUN node -e 'const s=process.env.GIT_SHA; require("fs").writeFileSync("release.json", JSON.stringify({ sha: s, release: s.slice(0, 12), builtAt: new Date().toISOString() }, null, 2) + "\n")'

FROM node:26.15-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e
ENV NODE_ENV=production
WORKDIR /app
# 실행에는 node만 있으면 된다. 빌드 도구(npm, npx, corepack)는 최종 이미지에서 뺀다
RUN rm -rf /usr/local/lib/node_modules /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack
COPY --from=build --chown=node:node /app/package.json ./
COPY --from=build --chown=node:node /app/node_modules ./node_modules
COPY --from=build --chown=node:node /app/dist ./dist
COPY --from=build --chown=node:node /app/release.json ./
USER node
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=3 \
  CMD node -e "fetch('http://127.0.0.1:' + (process.env.PORT || 3000) + '/').then(r => process.exit(r.status < 500 ? 0 : 1), () => process.exit(1))"
CMD ["node", "dist/main"]
