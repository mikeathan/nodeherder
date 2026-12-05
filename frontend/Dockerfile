# Build Vue app
FROM node:24.23.0-alpine AS builder
WORKDIR /frontend

ARG MODE=production
# APP_VERSION is passed in from manage-stack.sh via --build-arg.
# It must be declared as ARG and then re-exported as ENV so that
# vite.config.js can read it via process.env.APP_VERSION at build time.
ARG APP_VERSION
ENV APP_VERSION=${APP_VERSION}

COPY package*.json ./
RUN npm ci
COPY . .

RUN npm run build -- --mode ${MODE}

# Nginx
FROM nginx:1.31.10-alpine
ARG APP_VERSION
LABEL org.opencontainers.image.version=${APP_VERSION}
WORKDIR /usr/share/nginx/html

# The floating nginx tag can trail Alpine security updates. Upgrade the base packages so the
# image carries the current OpenSSL, libxml2 and BusyBox fixes that Trivy gates on.
RUN apk upgrade --no-cache

# Clean default nginx config
RUN rm /etc/nginx/conf.d/default.conf

# Copy your config 
COPY config/nginx.conf /etc/nginx/conf.d/default.conf

# Copy built app
COPY --from=builder /frontend/dist .

EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
