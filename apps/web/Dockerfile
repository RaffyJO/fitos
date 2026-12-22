# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Build the SPA, then serve it from nginx together with the API proxy, so the
# browser sees a single origin (required for SameSite cookies and a tight CSP).

FROM node:24-alpine AS build

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts

COPY . .
RUN npm run build

FROM nginx:1.29-alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY security-headers.conf /etc/nginx/snippets/security-headers.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 80
