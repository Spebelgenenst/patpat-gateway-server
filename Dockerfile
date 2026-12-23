FROM eclipse-temurin:21-jdk AS build
WORKDIR /src
COPY . .
RUN chmod +x gradlew && ./gradlew --no-daemon jar

FROM eclipse-temurin:21-jre
COPY --from=build /src/build/libs/patpat-gateway-server-*.jar /app/gateway.jar
RUN useradd --system --uid 10001 gateway && mkdir /data && chown gateway /data
USER gateway
# config.json and player-list.txt
VOLUME /data
EXPOSE 25580
ENTRYPOINT ["java", "-Xmx128M", "-jar", "/app/gateway.jar", "/data"]
