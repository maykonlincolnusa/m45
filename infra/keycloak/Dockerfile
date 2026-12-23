# Keycloak with build-time options baked in (start --optimized): faster start, less memory at boot.
FROM quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165 AS builder
ENV KC_DB=postgres \
    KC_HEALTH_ENABLED=true \
    KC_METRICS_ENABLED=false \
    KC_CACHE=local
RUN /opt/keycloak/bin/kc.sh build

FROM quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165
COPY --from=builder /opt/keycloak/ /opt/keycloak/
COPY --chown=1000:0 realm-torre.json /opt/keycloak/data/import/realm-torre.json
USER 1000
ENTRYPOINT ["/opt/keycloak/bin/kc.sh"]
