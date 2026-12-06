# Build the static bundle natively; the result is architecture-independent. Without
# this, Buildx runs npm under QEMU for arm64, which dominated the release duration.
FROM --platform=$BUILDPLATFORM node:24.23.0-alpine AS builder
WORKDIR /frontend

ARG MODE=production
# APP_VERSION is passed in from manage-stack.sh via --build-arg.
# It must be declared as ARG and then re-exported as ENV so that
# vite.config.js can read it via process.env.APP_VERSION at build time.
COPY package*.json ./
RUN npm ci
COPY . .

# Set the version after installing dependencies so a version change does not
# invalidate the npm cache layer shared by CI and local builds.
ARG APP_VERSION
ENV APP_VERSION=${APP_VERSION}

RUN npm run build -- --mode ${MODE}

# Nginx
FROM nginx:1.31.10-alpine
ARG APP_VERSION
LABEL org.opencontainers.image.version=${APP_VERSION}
WORKDIR /usr/share/nginx/html

# The floating nginx tag can trail Alpine security updates. Upgrade the base packages so the
# image carries the current OpenSSL, libxml2 and BusyBox fixes that Trivy gates on.
RUN apk upgrade --no-cache

# Copy the server config over the image default; COPY replaces the file, so no
# target-stage `rm` (and the arm64 emulation it needs) is required.
COPY config/nginx.conf /etc/nginx/conf.d/default.conf

# Copy built app
COPY --from=builder /frontend/dist .

EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
