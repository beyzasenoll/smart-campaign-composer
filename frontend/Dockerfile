FROM node:24.24.0-alpine AS build
WORKDIR /page
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# This variant of nginx doesn't run as root.
FROM nginxinc/nginx-unprivileged:1.30.6-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /page/dist /usr/share/nginx/html
