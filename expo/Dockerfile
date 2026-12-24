# 베이스 이미지는 digest로 고정한다. 태그만 있는 줄은 .github/scripts/pin-base-images.sh 로 고정한다
FROM eclipse-temurin:21-jdk@sha256:a23dfdaf46f0fed2a5332565fe504fc02cfe0149ca68f6a58722ab96020cf68d AS build
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
WORKDIR /app
COPY gradlew settings.gradle.kts build.gradle.kts ./
COPY gradle ./gradle
COPY src ./src
# 테스트는 CI가 맡는다. 이미지 빌드는 실행 가능한 jar만 만든다
RUN --mount=type=cache,target=/root/.gradle \
    ./gradlew bootJar --no-daemon \
 && cp "$(find build/libs -name '*.jar' ! -name '*-plain.jar' | head -n1)" app.jar

FROM eclipse-temurin:21-jre@sha256:29a28010cbba870b62ada5c495c258393aef8476c9ba886059de4901024bbd6b
WORKDIR /app
RUN groupadd --system app && useradd --system --gid app --no-create-home app \
 && mkdir -p /app/data/images && chown -R app:app /app/data
COPY --from=build --chown=app:app /app/app.jar app.jar
USER app
# 시간대 없는 컬럼에 LocalDateTime.now()를 저장하는 코드가 있어 JVM 시간대를 한국 시간으로 맞춘다
ENV TZ=Asia/Seoul
# 업로드 이미지 저장 폴더. /app은 root 소유라 app 사용자가 쓸 수 있는 폴더를 따로 둔다.
# 재배포해도 파일이 남도록 compose에서 이 경로에 볼륨을 연결해야 한다
ENV IMAGE_STORAGE_DIRECTORY=/app/data/images
EXPOSE 8080
# 포트는 실행할 때의 SERVER_PORT를 따른다. 이미지에 curl이 없어 bash /dev/tcp로 묻는다
HEALTHCHECK --interval=10s --timeout=5s --start-period=60s --retries=3 \
  CMD bash -c 'exec 3<>/dev/tcp/127.0.0.1/${SERVER_PORT:-8080} && printf "GET /actuator/health/readiness HTTP/1.0\r\nHost: localhost\r\n\r\n" >&3 && head -n1 <&3 | grep -qE "^HTTP/[0-9.]+ 200"'
# 힙은 컨테이너 메모리 제한의 75%. JAVA_TOOL_OPTIONS는 stderr에 평문 줄을 남겨 JSON 로그 규칙과 어긋나므로 쓰지 않는다
ENTRYPOINT ["java", "-XX:MaxRAMPercentage=75", "-jar", "app.jar"]
