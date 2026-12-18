<p align="center">
  <img src="assets/gateway.png" alt="GATEWAY" width="360" />
</p>

# GATEWAY

GATEWAY es una plantilla base de autenticación **passwordless** con dos métodos: códigos OTP de seis dígitos enviados por correo electrónico y autenticación con **Google mediante OpenID Connect (OAuth 2.0 Authorization Code + PKCE)**. No se almacenan contraseñas: en ambos casos GATEWAY emite su propia sesión local persistente de 30 días con cookie `HttpOnly` (`auth_session`). Incluye registro y login, protección con Cloudflare Turnstile, envío de correo con Resend y una pantalla protegida `/continue`. El frontend es una SPA en React y el backend es una API REST en Go; ambos se ejecutan con PostgreSQL dentro de Docker Compose.

> **Uso de marca y recursos gráficos:** los logotipos, ilustraciones y demás recursos gráficos originales de GATEWAY están reservados y no están cubiertos por la licencia del código fuente. Consulta [ASSETS-LICENSE.md](ASSETS-LICENSE.md). Su reutilización requiere autorización expresa de su titular.

## 1. Arquitectura y servicios

```text
Navegador
   │  http://localhost:3000
   ▼
frontend (React + Vite + TypeScript + Tailwind + Lucide)
   │  /api/v1  → proxy de Vite
   ▼
backend (API Go, /api/v1)
   ├──► db (PostgreSQL 17)
   ├──► Resend (https://api.resend.com/emails)
   ├──► Cloudflare Turnstile (https://challenges.cloudflare.com/turnstile/v0/siteverify)
   └──► Google OIDC (https://accounts.google.com, https://oauth2.googleapis.com/token)
```

- **frontend**: React 19, Vite 6, TypeScript, Tailwind CSS 4 y Lucide. Se construye con Node 22 y se sirve con `vite preview` en el puerto `3000` del contenedor. El navegador consume la API mediante rutas relativas `/api/v1`; Vite las reenvía al servicio interno `backend:8080` (con `xfwd` para propagar la IP real). No se publica HTML desde el backend.
- **backend**: API REST en Go 1.25 (`net/http`), con `pgx/v5` para PostgreSQL. Expone `/api/v1`, ejecuta las migraciones SQL embebidas al arrancar y usa el módulo `auth` y `users`. El contenedor escucha en `8080`, pero el puerto del host queda enlazado solo a `127.0.0.1:8080` por defecto.
- **db**: PostgreSQL 17 Alpine con el volumen persistente `postgres_data`. No publica ningún puerto al host en el Compose actual; solo es accesible desde la red interna `auth_net`.
- **Resend**: proveedor de correo. Con `RESEND_API_KEY=dev_mock` (o vacía) se usa un emisor simulado que escribe el OTP en los logs del backend; con una clave real se envía el correo HTML (con alternativa en texto plano) por la API de Resend.
- **Cloudflare Turnstile**: protege las solicitudes de OTP y la verificación del código. El frontend obtiene el token con el widget y el backend lo valida contra `siteverify`, comprobando también la acción (`login`/`register` y `login_verify`/`register_verify`).
- **Google OIDC** (opcional): flujo OAuth 2.0 Authorization Code con PKCE, `state` y `nonce` gestionados por el backend en cookies `HttpOnly` temporales. El backend intercambia el código, verifica criptográficamente el ID token con `go-oidc` y crea su propia sesión `auth_session`; el frontend nunca recibe tokens de Google. Está deshabilitado por defecto (`GOOGLE_OAUTH_ENABLED=false`) y no afecta al flujo OTP.

Endpoints principales bajo `/api/v1`:

| Método | Ruta | Descripción |
| --- | --- | --- |
| GET | `/api/v1/health` | Estado del servicio y de la conexión a PostgreSQL |
| POST | `/api/v1/auth/register/request-otp` | Solicita OTP para registro (`full_name`, `email`, `turnstile_token`) |
| POST | `/api/v1/auth/register/verify-otp` | Verifica OTP, crea el usuario y la sesión |
| POST | `/api/v1/auth/login/request-otp` | Solicita OTP para inicio de sesión (`email`, `turnstile_token`) |
| POST | `/api/v1/auth/login/verify-otp` | Verifica OTP y crea la sesión |
| GET | `/api/v1/auth/providers` | Indica qué proveedores alternativos están configurados (`{ "google": true|false }`) sin revelar secretos |
| GET | `/api/v1/auth/google/start` | Inicia el flujo OAuth/OIDC con Google (genera state, nonce y PKCE y redirige a Google) |
| GET | `/api/v1/auth/google/callback` | Callback de Google: valida la identidad, autentica la cuenta Google existente por `sub` o crea una cuenta Google nueva independiente; redirige a `/continue` o `/login?error=...` |
| GET | `/api/v1/auth/me` | Devuelve el usuario autenticado (requiere cookie `auth_session`) |
| POST | `/api/v1/auth/logout` | Revoca la sesión en la base de datos y borra la cookie (igual para OTP y Google) |

Las rutas del frontend son `/login`, `/register` y `/continue` (ruta protegida tras autenticarse).

## 2. Requisitos previos

### Ruta recomendada: Docker Compose

No necesitas instalar Go, Node.js ni PostgreSQL en tu máquina.

- **Git** para clonar el repositorio (o descargar el ZIP y descomprimirlo).
- **Docker Desktop** actualizado en Windows o macOS, o **Docker Engine** en Linux, con el daemon iniciado.
- **Docker Compose v2** (comando `docker compose`, con espacio).
- **make** es opcional: el `Makefile` facilita los comandos, pero puedes usar `docker compose` directamente.

### Ruta alternativa sin contenedores (solo desarrollo)

- **Go 1.25.0** (versión declarada en `backend/go.mod`).
- **Node.js 22** y **npm** (el `frontend/Dockerfile` usa Node 22).
- **PostgreSQL 17** accesible desde tu máquina.

## 3. Instalación inicial recomendada con Docker Compose

Desde la raíz del repositorio:

```bash
# Crear el archivo local de variables de entorno.
cp .env.example .env

# Construir las imágenes y levantar PostgreSQL, backend y frontend.
docker compose up -d --build

# Revisar el estado de los servicios.
docker compose ps

# Consultar los logs si algún servicio no inicia.
docker compose logs -f
```

Alternativa con `make` (si lo tienes instalado):

```bash
make up
```

`make up` copia `.env.example` a `.env` cuando `.env` no existe y después ejecuta `docker compose up -d --build`. Si no tienes `make`, usa los comandos Docker anteriores.

El arranque es secuencial gracias a los healthchecks: primero `db` (healthy), después `backend` (healthy) y por último `frontend`.

## 4. Configuración de variables de entorno

Copia `.env.example` a `.env` y ajusta los valores. El archivo `.env` está ignorado por Git; no lo subas al repositorio. Docker Compose lee `.env` automáticamente para interpolar las variables del `docker-compose.yml`.

### PostgreSQL

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `POSTGRES_USER` | `gateway` | Usuario de PostgreSQL (creado al inicializar el volumen) |
| `POSTGRES_PASSWORD` | `gateway` | Contraseña de PostgreSQL; valor solo para desarrollo |
| `POSTGRES_DB` | `gateway` | Nombre de la base de datos |
| `POSTGRES_PORT` | `5432` | Puerto opcional del host para conectar DBeaver; solo se usa con `docker-compose.dbeaver.yml`. No cambia el puerto interno `5432` ni `DATABASE_URL` |

Con las variables `POSTGRES_USER`, `POSTGRES_PASSWORD` y `POSTGRES_DB`, Compose construye internamente `DATABASE_URL` para el backend: `postgres://USUARIO:CONTRASEÑA@db:5432/BASE?sslmode=disable`. No hace falta definir `DATABASE_URL` en `.env` para Docker. El Compose base mantiene PostgreSQL aislado de los puertos del host; el overlay opcional `docker-compose.dbeaver.yml` publica el puerto únicamente en `127.0.0.1` usando `POSTGRES_PORT`.

### Backend

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `BACKEND_PORT` | `8080` | Puerto del host donde se publica la API; se enlaza a `127.0.0.1`. Dentro del contenedor el backend siempre escucha en `8080` |
| `APP_ENV` | `development` | Entorno de la aplicación. `production` exige `FRONTEND_ORIGIN` HTTPS y `COOKIE_SECURE=true` |
| `FRONTEND_ORIGIN` | `http://localhost:3000` | Origen permitido por CORS en el backend **y origen al que el navegador vuelve tras completar Google OAuth** (`/continue` o `/login?error=...`). Debe ser una URL absoluta `http`/`https` con host, sin usuario/contraseña, query, fragmento ni ruta (se normaliza quitando la barra final). En producción exige HTTPS |
| `COOKIE_SECURE` | `false` | Si es `true`, las cookies `auth_session` y OAuth temporales solo se envían por HTTPS (`Secure`). En local por HTTP debe ser `false`; en producción debe ser `true` |
| `RESEND_API_KEY` | `dev_mock` | Clave de API de Resend. Con `dev_mock` o vacía se usa el emisor simulado (modo desarrollo) |
| `RESEND_FROM_EMAIL` | `"GATEWAY <onboarding@resend.dev>"` | Remitente del correo. El valor de ejemplo es solo para desarrollo |
| `OTP_SECRET` | `change-me-with-openssl-rand-hex-32` | Secreto (pepper) para el HMAC-SHA256 de los OTP. El valor de ejemplo es un placeholder; cámbialo por uno aleatorio |
| `TURNSTILE_SECRET_KEY` | `1x0000000000000000000000000000000AA` | Secret key de Cloudflare Turnstile. El valor de ejemplo es la clave oficial de prueba (solo desarrollo) |
| `TURNSTILE_ENABLED` | `true` | Activa la validación Turnstile. `false` solo omite la validación en entornos distintos de `production` (en producción se ignora y se mantiene activa) |
| `GOOGLE_OAUTH_ENABLED` | `false` | Activa (`true`) o desactiva (`false`) el acceso con Google. En `false` no se exigen credenciales de Google y el flujo OTP sigue funcionando igual |
| `GOOGLE_CLIENT_ID` | vacío | Client ID del cliente OAuth de tipo «Aplicación web» de Google Cloud. Obligatorio si `GOOGLE_OAUTH_ENABLED=true` |
| `GOOGLE_CLIENT_SECRET` | vacío | Client Secret del cliente OAuth. Solo vive en el backend; nunca se expone al frontend ni en respuestas HTTP. Obligatorio si `GOOGLE_OAUTH_ENABLED=true` |
| `GOOGLE_REDIRECT_URL` | `http://localhost:3000/api/v1/auth/google/callback` | Callback externo al que Google devuelve el navegador; debe coincidir carácter por carácter con la URI autorizada en Google Cloud. No es el destino posterior al login (ese es `FRONTEND_ORIGIN`) ni `backend:8080`. Obligatoria si `GOOGLE_OAUTH_ENABLED=true` |

### Frontend

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `FRONTEND_PORT` | `3000` | Puerto del host donde se publica el frontend |
| `ALLOWED_HOSTS` | `localhost,127.0.0.1` | Lista separada por comas de hosts que Vite acepta en `server`/`preview`. **No decide la redirección OAuth**. Debe incluir los hosts con los que accedes al frontend; en producción añade tu dominio |
| `VITE_TURNSTILE_SITE_KEY` | `1x00000000000000000000AA` | Site key pública de Turnstile. Vite la incrusta en el bundle al construir la imagen frontend; si la cambias, reconstruye el frontend (`docker compose up -d --build frontend`). El valor de ejemplo es la site key oficial de prueba (solo desarrollo) |

Notas importantes:

- **`RESEND_API_KEY=dev_mock` o vacía** activa el emisor simulado: no se envía ningún correo real y el OTP se escribe en los logs del backend. Para verlo:
  ```bash
  docker compose logs -f backend
  ```
- **`OTP_SECRET`** es un secreto usado para el HMAC de los OTP. El valor de `.env.example` es un placeholder; genera uno aleatorio con `openssl rand -hex 32`.
- **`VITE_TURNSTILE_SITE_KEY`** se incrusta en el bundle durante la construcción de la imagen frontend. Al cambiarlo, reconstruye el frontend con `docker compose up -d --build frontend`.
- **`ALLOWED_HOSTS`** debe incluir los hosts usados para acceder al frontend; si no, Vite responde con error de host no permitido. No controla a qué dominio redirige el backend tras OAuth: eso depende solo de `FRONTEND_ORIGIN`.
- **No confundas `FRONTEND_ORIGIN`, `GOOGLE_REDIRECT_URL` y `ALLOWED_HOSTS`:** `FRONTEND_ORIGIN` es el destino al que vuelve el navegador después de Google (y el origen CORS); `GOOGLE_REDIRECT_URL` es la URI a la que Google devuelve el navegador durante el callback; `ALLOWED_HOSTS` solo lista hosts aceptados por Vite. En pruebas locales las dos primeras deben usar el mismo host base `http://localhost:3000`.
- **Validación al arrancar:** el backend valida y normaliza `FRONTEND_ORIGIN` siempre (aunque Google esté deshabilitado) y rechaza valores con ruta distinta de `/`, query, fragmento, usuario/contraseña o esquema inválido. Con `APP_ENV=production` exige `FRONTEND_ORIGIN` HTTPS y `COOKIE_SECURE=true`. En desarrollo con `APP_ENV=development` permite `http://localhost:3000` y `http://127.0.0.1:3000`; si usas otro host emite un warning claro al arrancar porque las redirecciones OAuth saldrán del entorno local. Al arrancar, los logs INFO muestran `app_env`, `frontend_origin`, `google_redirect_url` y `google_oauth_enabled` (nunca el Client Secret).
- **Google OAuth** está deshabilitado por defecto. Con `GOOGLE_OAUTH_ENABLED=false` no hace falta configurar las variables `GOOGLE_*` y el método OTP sigue funcionando normalmente. Al pasar a `true`, el backend valida al arrancar que `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` y `GOOGLE_REDIRECT_URL` estén presentes y sean válidos; si faltan, la API no arranca y muestra un error claro. En `.env` solo se guarda el secreto en el backend; no hay variables `VITE_GOOGLE_*` ni carga de Google Identity Services en el navegador.
- Los valores de ejemplo de PostgreSQL, Resend, Turnstile y `OTP_SECRET` son de desarrollo. No los uses en producción.

## 5. Ejecución y acceso local

Con el stack levantado:

- **Frontend:** http://localhost:3000 (redirige a `/login` o `/continue` según la sesión).
- **Health check de la API (directo):** http://localhost:8080/api/v1/health (el backend escucha en `127.0.0.1:8080` del host).
- **Health check a través del proxy del frontend:** http://localhost:3000/api/v1/health.
- **Base de datos:** el Compose base (`docker-compose.yml`) no publica el puerto de PostgreSQL al host. Para conectarte con una herramienta externa local usa el overlay opcional `docker-compose.dbeaver.yml` (ver abajo), que publica solo en loopback. Para usar `psql` dentro del contenedor sin overlay:
  ```bash
  docker compose exec db psql -U gateway -d gateway
  ```
  (ajusta usuario y base si cambiaste `POSTGRES_USER`/`POSTGRES_DB`).

El frontend llama a `/api/v1` en el mismo origen (`http://localhost:3000`) y Vite redirige esas peticiones a `http://backend:8080` dentro de la red `auth_net`. Por eso las cookies de sesión funcionan sin configurar CORS entre puertos.

### Conectar PostgreSQL desde DBeaver (desarrollo local)

El archivo base `docker-compose.yml` mantiene PostgreSQL aislado de los puertos del host. Para inspeccionar o administrar la base local desde DBeaver sin modificar el Compose base ni la conexión interna del backend (`db:5432`), se incluye el overlay opcional `docker-compose.dbeaver.yml`:

```yaml
services:
  db:
    ports:
      - "127.0.0.1:${POSTGRES_PORT:-5432}:5432"
```

El overlay solo añade una publicación del puerto del host enlazada explícitamente a `127.0.0.1`; no cambia la imagen, el volumen, el healthcheck, las credenciales, la red ni el puerto interno `5432` de PostgreSQL. El backend sigue usando `db:5432` dentro de `auth_net`.

Iniciar GATEWAY con acceso para DBeaver desde la raíz del proyecto:

```bash
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml up -d --build
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml ps
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml port db 5432
```

La última orden debe mostrar un binding local como `127.0.0.1:5432` (o `127.0.0.1:${POSTGRES_PORT}` si cambiaste el puerto del host). Para revisar los logs de PostgreSQL:

```bash
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml logs -f db
```

Mientras uses el overlay, incluye ambos `-f` en los comandos Compose que consulten o administren ese stack (`ps`, `logs`, `up`, `down`). No ejecutes `down -v` como parte de esta tarea.

Datos de conexión en DBeaver Community:

1. Instala y abre DBeaver Community.
2. Selecciona **New Database Connection**.
3. Elige el driver **PostgreSQL**.
4. Completa los campos:

| Campo de DBeaver | Valor local predeterminado |
| --- | --- |
| Host | `127.0.0.1` |
| Port | `5432` (o el valor de `POSTGRES_PORT` en `.env`) |
| Database | `gateway` (o el valor de `POSTGRES_DB` en `.env`) |
| Username | `gateway` (o el valor de `POSTGRES_USER` en `.env`) |
| Password | El valor de `POSTGRES_PASSWORD` en tu `.env` |
| SSL | Deshabilitado para esta conexión local de desarrollo |

5. Pulsa **Test Connection**.
6. Si DBeaver solicita descargar el driver PostgreSQL, permite la descarga del driver oficial desde DBeaver.
7. Guarda la conexión con un nombre reconocible, por ejemplo `GATEWAY - Local Docker`.

Puedes probar la conexión con una consulta simple:

```sql
SELECT current_database(), current_user, version();
```

La base visible debe ser la indicada por `POSTGRES_DB` (`gateway` en los valores de ejemplo). No escribas contraseñas privadas reales en el README, capturas, logs ni commits; consulta siempre tu `.env` local.

Si el puerto `5432` ya está ocupado en tu equipo:

1. Cambia en `.env`:
   ```dotenv
   POSTGRES_PORT=5433
   ```
2. Vuelve a aplicar la configuración Compose con el overlay:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml up -d
   ```
3. En DBeaver usa `127.0.0.1` y el puerto `5433`, manteniendo el resto de credenciales.

El puerto del host (`POSTGRES_PORT`) puede cambiar sin tocar el puerto interno de PostgreSQL, que siempre sigue siendo `5432` dentro del contenedor. No modifiques `DATABASE_URL` ni el destino `db:5432` del backend por este motivo.

Para volver al arranque normal sin publicar el puerto de PostgreSQL:

```bash
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml down
docker compose up -d --build
```

Seguridad y límites de uso:

- El acceso directo a PostgreSQL es una comodidad de desarrollo local, no una interfaz pública.
- El binding del overlay es exclusivamente `127.0.0.1`; no uses `5432:5432`, `0.0.0.0` ni publiques el puerto en producción.
- No abras el puerto `5432`/`5433` en el router, firewall o Cloudflare Tunnel.
- `POSTGRES_USER` es el usuario administrativo inicializado por la imagen de PostgreSQL, por lo que la credencial de DBeaver tiene privilegios elevados en esta base local; trátala como secreta y no la reutilices en producción.
- En producción, usa acceso administrativo privado mediante VPN, túnel SSH o la herramienta de administración de la infraestructura, con TLS y credenciales de privilegio mínimo; no uses este overlay local.

## 6. Cómo obtener el OTP en desarrollo local

Con `RESEND_API_KEY=dev_mock` (valor por defecto de `.env.example`) o vacía, el backend usa el emisor simulado `devSender`: no llama a Resend y escribe el código OTP en sus logs.

```bash
docker compose logs -f backend
```

Busca una línea similar a:

```text
msg="DEV EMAIL (Resend mock): OTP code" to=tu@correo.com purpose=login code=123456 expires_in=10m0s
```

Copia el valor de `code` e introdúcelo en la pantalla «Revisa tu correo». El campo `purpose` indica si el código es para `login` o `register`. El código expira a los 10 minutos y es de un solo uso.

Si configuras una `RESEND_API_KEY` real, el emisor simulado deja de usarse, el OTP ya no se imprime en los logs y el correo se envía por Resend.

## 7. Configuración del envío real con Resend

1. Crea o configura una cuenta en [Resend](https://resend.com) y genera una API key.
2. Verifica el dominio remitente en Resend y completa los registros DNS (SPF/DKIM) que indique el proveedor.
3. En `.env`, asigna tu clave real a `RESEND_API_KEY`.
4. Configura `RESEND_FROM_EMAIL` con una dirección de un dominio verificado, por ejemplo `GATEWAY <no-reply@tudominio.com>`.
5. Reconstruye y reinicia el backend:
   ```bash
   docker compose up -d --build backend
   ```
6. Revisa los logs (`docker compose logs -f backend`) y prueba un envío real solicitando un OTP.

`onboarding@resend.dev` es el remitente de ejemplo del entorno de desarrollo; no debe usarse como remitente definitivo de producción. El correo enviado incluye versión HTML y alternativa en texto plano (`text`) en el payload de Resend.

## 8. Configuración de Turnstile

`.env.example` incluye las claves oficiales de prueba de Cloudflare Turnstile para desarrollo local:

- Site key de prueba: `1x00000000000000000000AA` (`VITE_TURNSTILE_SITE_KEY`)
- Secret key de prueba: `1x0000000000000000000000000000000AA` (`TURNSTILE_SECRET_KEY`)

Para producción (o para probar el flujo real con widget propio):

1. Crea un widget en el panel de Cloudflare Turnstile con el dominio donde se usará la aplicación.
2. Copia la **site key** pública en `VITE_TURNSTILE_SITE_KEY`.
3. Copia la **secret key** en `TURNSTILE_SECRET_KEY` (solo backend; nunca en el frontend ni en el repositorio).
4. Reconstruye el frontend para incrustar la nueva site key pública en el bundle:
   ```bash
   docker compose up -d --build frontend
   ```
5. Reconstruye el backend si cambiaste la secret key:
   ```bash
   docker compose up -d --build backend
   ```

El backend valida `success` y la acción (`action`) devuelta por Cloudflare: `login`/`register` al solicitar el OTP y `login_verify`/`register_verify` al verificar el código (el reenvío de OTP usa el widget del Paso 2 con su acción `*_verify`).

Nota sobre desarrollo local: con las claves oficiales de prueba, `siteverify` responde `success: true` pero no devuelve el campo `action`, por lo que la validación estricta de acción del backend rechazará el token. Para probar el flujo completo en local usa las claves reales de tu widget o, solo en desarrollo (`APP_ENV` distinto de `production`), pon `TURNSTILE_ENABLED=false` para omitir la verificación. En producción `TURNSTILE_ENABLED=false` se ignora.

## 9. Autenticación con Google (OIDC)

GATEWAY ofrece dos métodos que conviven y comparten la misma sesión local (`auth_session`):

- **Passwordless por correo (OTP):** el usuario introduce su correo, recibe un código de seis dígitos por Resend (o lo lee en los logs con `dev_mock`) y lo verifica. No hay contraseña.
- **Google (OpenID Connect):** el usuario pulsa «Continuar con Google», autoriza en Google y vuelve a GATEWAY. El backend verifica el ID token de Google y emite su propia sesión; **no se almacena ninguna contraseña** y GATEWAY no usa la sesión de Google como sesión de la aplicación. El cierre de sesión (`/api/v1/auth/logout`) solo revoca la sesión local de GATEWAY, no la de Google.

### Flujo

1. En `/login` y en el paso inicial de `/register`, el frontend consulta `GET /api/v1/auth/providers`. Si `{ "google": true }`, muestra el separador «o» y el botón «Continuar con Google» (enlace de página completa a `GET /api/v1/auth/google/start`). Si Google está deshabilitado, no muestra ningún botón.
2. `GET /api/v1/auth/google/start` genera `state` y `nonce` con `crypto/rand` y un `code_verifier` PKCE con `golang.org/x/oauth2` (`S256`). Guarda los tres valores en cookies temporales propias de GATEWAY (`gw_google_state`, `gw_google_nonce`, `gw_google_pkce`), `HttpOnly`, `SameSite=Lax`, `Path=/api/v1/auth/google/callback`, `Secure` según `COOKIE_SECURE` y 10 minutos de vida, y redirige a Google con los scopes mínimos `openid email profile`.
3. Google devuelve al callback configurado en `GOOGLE_REDIRECT_URL`. El backend exige que las tres cookies y el parámetro `state` estén presentes, compara `state` en tiempo constante y borra siempre las cookies temporales (éxito, cancelación o error).
4. El backend intercambia el `code` incluyendo el `code_verifier` (PKCE) y verifica criptográficamente el ID token con `github.com/coreos/go-oidc/v3/oidc` (firma, emisor, audiencia = `GOOGLE_CLIENT_ID`, expiración). Además comprueba `nonce`, que `sub` exista, que el email sea válido y que `email_verified` sea `true`. No se usan tokens de Google como sesión ni se guardan access/refresh tokens.
5. Resolución transaccional por identidad (migraciones `002_google_oauth.sql`, `003_google_identity_origin.sql` y `004_independent_accounts_by_provider.sql`, tabla `user_identities`):
   - **Google** resuelve exclusivamente por `(provider='google', provider_subject=sub)`. Si la identidad `google_signup` existe, autentica su `users.id` sin consultar ni sobrescribir nombre/correo. Si no existe, crea un usuario nuevo y su identidad `google_signup` en la misma transacción, aunque ya existan una o varias cuentas (OTP u otras) con el mismo correo. Nunca rechaza ni vincula por coincidencia de email.
   - **Email OTP** resuelve exclusivamente por `(provider='email_otp', provider_subject=correo_normalizado)`. El registro crea usuario e identidad `otp_signup` de forma atómica; el login y la solicitud de código buscan solo esa identidad y nunca usan `users.email` para elegir cuenta.
   - La coincidencia de correo entre proveedores no fusiona ni comparte cuentas, nombres, sesiones ni datos: cada método tiene su propio `users.id`.
   - Restricciones `UNIQUE(provider, provider_subject)` y `UNIQUE(user_id)` garantizan una identidad por cuenta; los reintentos ante conflictos concurrentes del mismo `sub` devuelven siempre el mismo `users.id` y nunca convierten un conflicto en autenticación de otra cuenta.
6. Se crea una sesión propia persistente de GATEWAY con el mismo mecanismo que OTP (`sessions` guarda solo el hash del token, `remember_me=true` y expiración absoluta a 30 días) y se emite la cookie `auth_session` persistente (`Max-Age=2592000`, `Expires` a 30 días, `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` según configuración).
7. El backend responde con `303 See Other` a `FRONTEND_ORIGIN/continue`. El frontend recarga, `AuthContext` consulta `GET /api/v1/auth/me` y `ContinuePage` muestra el nombre y correo del usuario local. «Cerrar sesión» llama a `/api/v1/auth/logout` y revoca la sesión local.
8. Errores: el backend redirige a `FRONTEND_ORIGIN/login?error=<código>` con códigos estables (`google_oauth_cancelled`, `google_oauth_failed`, `google_oauth_not_configured`). El frontend solo traduce códigos de una lista blanca a mensajes en español, limpia el parámetro `error` de la URL y nunca muestra `error_description` ni detalles internos. No se acepta `return_to` ni ninguna URL de retorno arbitraria.

### Cuentas independientes por método de autenticación

GATEWAY trata cada método de autenticación como una cuenta independiente aunque compartan la misma dirección de correo:

- **Passwordless / Email OTP** es el acceso sin contraseña mediante un código de seis dígitos enviado al correo. Su identidad es `(provider='email_otp', provider_subject=correo_normalizado)` y su usuario se crea con `link_origin='otp_signup'`.
- **Google OAuth / OpenID Connect** es el acceso mediante Google con Authorization Code + PKCE y validación del ID token. Su identidad es `(provider='google', provider_subject=sub)` y su usuario se crea con `link_origin='google_signup'`. El `sub` verificado de Google es el identificador estable, nunca el correo.
- `users.email` ya **no es único globalmente**: puede haber varias filas en `users` con el mismo correo, cada una con distinto `users.id`, nombre, sesiones y datos. `users.email` se conserva `NOT NULL` y normalizado, con un índice no único `idx_users_email` para consultas administrativas.
- Cada cuenta tiene **exactamente una identidad de autenticación** (`UNIQUE(user_id)` en `user_identities`), y cada identidad pertenece a una sola cuenta (`UNIQUE(provider, provider_subject)`). No hay índice único sobre `email_at_link`.
- **La coincidencia de correo no vincula ni fusiona cuentas.** No existe vinculación automática ni manual de métodos en esta versión. Si una persona se registra con OTP usando un correo y luego entra con Google usando el mismo correo, Google crea otra cuenta con otro `users.id`; al volver por OTP entra en la cuenta OTP y al volver por Google con el mismo `sub` entra en la cuenta Google.
- Las sesiones se asocian a `users.id` (`sessions.user_id`): `ResolveSession()`, `/auth/me`, `ContinuePage` y logout operan con el ID de la sesión y nunca vuelven a resolver el usuario por correo. Cerrar sesión en una cuenta no revoca las sesiones de la otra.
- El registro OTP duplicado para la misma identidad `email_otp` responde `409` con el mensaje «Ya existe una cuenta registrada con acceso mediante código para este correo. Inicia sesión con tu código de verificación.». Un correo que solo tiene cuenta Google no impide registrar una cuenta OTP distinta; a la inversa, un intento de login OTP para un correo sin identidad `email_otp` devuelve el error controlado de cuenta no encontrada, sin autenticar la cuenta Google.

La migración incremental `004_independent_accounts_by_provider.sql`:
- Comprueba que no existan identidades del modelo anterior (`provider` distinto de `google` o `link_origin` distinto de `google_signup`), varias identidades por usuario ni correos normalizados ambiguos; si encuentra algún caso, aborta con un error descriptivo indicando las filas a revisar.
- Elimina la restricción única `users_email_key`, crea el índice no único `idx_users_email`, conserva las identidades Google `google_signup`, añade una identidad `email_otp`/`otp_signup` a cada cuenta histórica sin identidad y sustituye `UNIQUE(provider, user_id)` por `UNIQUE(user_id)`.
- No borra usuarios, identidades ni sesiones por sí sola. Si la base local conserva datos del modelo anterior, se recomienda vaciar únicamente la base local desechable de este proyecto y arrancar desde cero (ver más abajo).

Consultas de inspección (sin secretos ni tokens):

```sql
-- Cuentas que comparten un correo (puede haber una OTP y una Google con distinto id)
SELECT id, email, full_name, created_at
FROM users
WHERE email = 'kristkren@gmail.com'
ORDER BY created_at, id;

-- Identidades de esas cuentas: email_otp + correo_normalizado y google + sub
SELECT i.provider, i.provider_subject, i.user_id, i.link_origin, u.email, u.full_name
FROM user_identities i
JOIN users u ON u.id = i.user_id
WHERE u.email = 'kristkren@gmail.com'
ORDER BY i.provider;
```

Reinicio limpio de la base local desechable (advertencia: `docker compose down -v` elimina el volumen `postgres_data` de este proyecto y todos sus datos):

```bash
docker compose down -v --remove-orphans
docker compose up -d --build
```

No uses `docker compose down -v` en producción ni en una base que no sea local y desechable.

### Sesiones persistentes de 30 días

Todas las autenticaciones exitosas —registro Passwordless/Email OTP, login Passwordless/Email OTP y registro/inicio con Google OAuth— aplican exactamente la misma política de sesión local:

- Duración **absoluta de 30 días** (`2592000` segundos) desde el momento de la autenticación. No es una sesión indefinida ni renovable de forma deslizante en cada petición.
- En PostgreSQL, cada fila nueva de `sessions` guarda `remember_me=true`, el hash del token (nunca el token en claro) y `expires_at` a 30 días.
- En el navegador, la cookie `auth_session` se emite con `Max-Age=2592000` y `Expires` a 30 días, además de `HttpOnly`, `SameSite=Lax`, `Path=/` y `Secure` según `COOKIE_SECURE`. Es host-only (sin `Domain`).
- No existe casilla «Recordarme en este dispositivo» en el login ni en el registro: la persistencia es la política predeterminada del backend y no es seleccionable. El campo legado `remember_me` de las peticiones OTP se acepta por compatibilidad, pero se ignora; un cliente antiguo que envíe `remember_me: false` también recibe una sesión persistente de 30 días.
- La cookie permanece al cerrar y volver a abrir el navegador en el mismo perfil hasta que expira o se cierra sesión. En dispositivos compartidos o públicos el usuario debe cerrar sesión manualmente.
- Cerrar sesión (`/api/v1/auth/logout`) revoca la fila correspondiente en `sessions` y borra la cookie (`Max-Age=-1`, `Expires` en el pasado).
- Una sesión con `expires_at` vencido se rechaza aunque el navegador siga enviando la cookie. Las sesiones emitidas antes de este cambio no se extienden retroactivamente.
- En producción debe mantenerse HTTPS con `COOKIE_SECURE=true`; el token nunca se guarda en `localStorage`, `sessionStorage` ni JavaScript accesible, y la base de datos solo conserva su hash.

### Prueba local de Google OAuth (sin dominio público)

Durante las pruebas locales **todo el flujo debe permanecer en `http://localhost:3000`**: la página que abres, el callback de Google y el destino posterior al login. `a-415.win` **no debe usarse** como origen ni callback mientras no exista un frontend publicado con HTTPS y un proxy inverso funcionando hacia GATEWAY.

Valores locales exactos que debe contener `.env` (conserva tus `GOOGLE_CLIENT_ID` y `GOOGLE_CLIENT_SECRET` reales; no los sustituyas por placeholders ni los compartas):

```dotenv
APP_ENV=development
FRONTEND_ORIGIN=http://localhost:3000
COOKIE_SECURE=false

GOOGLE_OAUTH_ENABLED=true
GOOGLE_CLIENT_ID=TU_CLIENT_ID_REAL
GOOGLE_CLIENT_SECRET=TU_CLIENT_SECRET_REAL
GOOGLE_REDIRECT_URL=http://localhost:3000/api/v1/auth/google/callback

FRONTEND_PORT=3000
ALLOWED_HOSTS=localhost,127.0.0.1
```

En Google Cloud Console, el cliente OAuth de tipo **Aplicación web** debe tener exactamente:

- **Orígenes autorizados de JavaScript:** `http://localhost:3000`
- **URI de redireccionamiento autorizados:** `http://localhost:3000/api/v1/auth/google/callback`

La URI de callback debe coincidir carácter por carácter con `GOOGLE_REDIRECT_URL` (esquema, host, puerto y ruta, sin barra final). No añadas `a-415.win` a esta configuración de pruebas.

Cómo funciona cada variable y advertencias:

- **`FRONTEND_ORIGIN`** controla el destino al que el backend redirige el navegador tras el callback correcto (`FRONTEND_ORIGIN/continue`) y tras errores/cancelaciones (`FRONTEND_ORIGIN/login?error=...`). También se usa para CORS.
- **`GOOGLE_REDIRECT_URL`** controla únicamente el callback al que Google devuelve el navegador. No es el destino posterior al login ni debe apuntar a `http://backend:8080/...`; debe usar la URL pública que ve el navegador y pasa por el proxy de Vite.
- **`ALLOWED_HOSTS`** solo indica a Vite qué cabeceras `Host` acepta en `server`/`preview`. Que contenga un dominio no provoca ninguna redirección OAuth.
- **No mezcles hosts** (`localhost`, `127.0.0.1`, `a-415.win`) dentro de una misma prueba OAuth. Las cookies `auth_session` y temporales OAuth son host-only (no llevan `Domain`): si el callback termina en un host y la redirección cambia a otro, la cookie no se envía y `/continue` no reconoce la sesión.
- **Accede siempre con `http://localhost:3000/login` o `http://localhost:3000/register`** (ni `127.0.0.1`, ni `a-415.win`, ni combinaciones).
- **`COOKIE_SECURE=false`** es necesario para que las cookies funcionen sobre HTTP local; en producción HTTPS debe ser `true`. **`APP_ENV=development`** debe mantenerse durante las pruebas locales.
- **No uses `docker compose down -v`** para resolver este problema: elimina el volumen de PostgreSQL y los datos locales.

Tras editar `.env`, los cambios no afectan a un contenedor ya en ejecución: recrea al menos el backend (y el frontend si cambiaste `ALLOWED_HOSTS`):

```bash
docker compose up -d --force-recreate backend
docker compose up -d --force-recreate frontend
```

Comprueba los valores efectivos del contenedor (no muestra el Client Secret):

```bash
docker compose exec backend sh -lc 'printf "APP_ENV=%s\nFRONTEND_ORIGIN=%s\nGOOGLE_REDIRECT_URL=%s\nCOOKIE_SECURE=%s\n" "$APP_ENV" "$FRONTEND_ORIGIN" "$GOOGLE_REDIRECT_URL" "$COOKIE_SECURE"'
```

Salida esperada en local:

```text
APP_ENV=development
FRONTEND_ORIGIN=http://localhost:3000
GOOGLE_REDIRECT_URL=http://localhost:3000/api/v1/auth/google/callback
COOKIE_SECURE=false
```

Si `FRONTEND_ORIGIN` muestra `https://a-415.win`, el contenedor sigue con configuración de producción o con un `.env` incorrecto: corrige `.env` y recrea el backend. También puedes revisar los logs de arranque (`docker compose logs backend`): deben mostrar `app_env`, `frontend_origin`, `google_redirect_url` y `google_oauth_enabled` sin secretos.

Procedimiento manual de prueba local:

1. Copia `.env.example` a `.env` si todavía no existe.
2. Aplica los valores locales indicados arriba y añade el Client ID/Secret entregados por Google Cloud.
3. En Google Cloud, usa el cliente OAuth de tipo Aplicación web con el origen y callback `localhost` exactos.
4. Desde la raíz del proyecto ejecuta:
   ```bash
   docker compose up -d --build
   docker compose up -d --force-recreate backend
   docker compose up -d --force-recreate frontend
   docker compose ps
   ```
5. Comprueba el entorno efectivo con el comando de diagnóstico anterior.
6. Abre `http://localhost:3000/login`.
7. Pulsa «Continuar con Google».
8. Completa el consentimiento de Google.
9. Verifica que el navegador vuelve a `http://localhost:3000/continue` y muestra el nombre y correo de la cuenta Google.
10. Recarga `/continue` y confirma que la sesión sigue activa.
11. Cierra sesión y comprueba que vuelve a `http://localhost:3000/login`.
12. Repite la prueba desde `/register` con una cuenta Google nueva y confirma que el usuario se crea una sola vez.
13. Prueba con el mismo correo en ambos métodos: registra primero con OTP y luego entra con Google; deben existir dos cuentas con distinto `users.id` (OTP y Google), cada una con su identidad y sesiones independientes. Repite OTP y Google para confirmar que cada método vuelve siempre a su propia cuenta; cerrar sesión en una no revoca la otra.

No uses `docker compose down -v` en este procedimiento.

### Configurar Google Cloud (Google Auth Platform)

1. Selecciona el proyecto correcto en Google Cloud.
2. Completa **Branding / información visible de la aplicación** (nombre GATEWAY, email de soporte y datos requeridos).
3. Configura **Audience** según el público: para usuarios externos, añade las cuentas de prueba mientras la app siga en modo de pruebas; para uso interno de Google Workspace, usa audiencia interna solo si corresponde al dominio de la organización.
4. Crea un **OAuth Client ID** de tipo **Web application**.
5. Añade estos valores exactos para desarrollo local:
   - **Orígenes autorizados de JavaScript:** `http://localhost:3000` (solo esquema + host + puerto, sin ruta).
   - **URI de redireccionamiento autorizados:** `http://localhost:3000/api/v1/auth/google/callback` (debe coincidir carácter por carácter).
6. Copia el **Client ID** y el **Client Secret** al `.env` local (nunca los subas a Git) y activa Google:
   ```dotenv
   GOOGLE_OAUTH_ENABLED=true
   GOOGLE_CLIENT_ID=EL_ID_DE_CLIENTE_DE_GOOGLE
   GOOGLE_CLIENT_SECRET=EL_SECRETO_DEL_CLIENTE_DE_GOOGLE
   GOOGLE_REDIRECT_URL=http://localhost:3000/api/v1/auth/google/callback
   ```
7. Antes de desplegar, añade también los orígenes y callbacks HTTPS de producción (ver más abajo).
8. Completa la publicación/verificación que Google solicite antes de permitir usuarios fuera del grupo de pruebas, según el tipo de audiencia y la configuración final. El proyecto no queda verificado ni publicado en Google por el mero hecho de configurar las variables.

> **Importante sobre el callback:** aunque el handler vive en el backend Go, la URL externa usa `http://localhost:3000/api/v1/auth/google/callback` porque Vite reenvía `/api/v1` al servicio `backend:8080` tanto en `server` como en `preview`. No cambies a `localhost:8080` salvo que actualices también Google Cloud y `GOOGLE_REDIRECT_URL`.

### Habilitar, deshabilitar y recrear el backend

- Con `GOOGLE_OAUTH_ENABLED=false` (valor por defecto en `.env.example`), GATEWAY no exige credenciales de Google, `/api/v1/auth/providers` devuelve `{ "google": false }`, el botón no se muestra y el flujo OTP funciona igual.
- Con `GOOGLE_OAUTH_ENABLED=true`, el backend valida al arrancar `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` y `GOOGLE_REDIRECT_URL`; si faltan o la URL no es válida, la API no arranca y registra un error claro.
- Tras cambiar estas variables en `.env`, recrea el contenedor backend (no hace falta reconstruir la imagen si solo cambian valores de entorno; sí si cambió el código):
  ```bash
  docker compose up -d --force-recreate backend
  # o, si además cambió el código:
  docker compose up -d --build backend
  ```
- Habilitar o deshabilitar Google no requiere reconstruir el frontend: el botón depende de `/api/v1/auth/providers`.

### Configuración para producción (pendiente hasta desplegar)

Esta configuración **no está activa** y no debe aplicarse en local. `a-415.win` no tiene todavía la web ni el proxy inverso de GATEWAY desplegados; no lo uses como origen ni callback de producción hasta que existan un frontend publicado, HTTPS y un proxy inverso que entregue el flujo a GATEWAY.

Cuando el sitio real sí esté desplegado:

- `APP_ENV=production` y `COOKIE_SECURE=true` (el backend rechaza arrancar en producción con `FRONTEND_ORIGIN` HTTP o `COOKIE_SECURE=false`).
- `FRONTEND_ORIGIN` debe ser el origen HTTPS real del frontend, por ejemplo `https://tu-dominio-publico.example` (sin ruta ni barra final).
- `GOOGLE_REDIRECT_URL` debe ser el callback HTTPS público exacto que enruta al backend, por ejemplo `https://tu-dominio-publico.example/api/v1/auth/google/callback` (nunca `backend:8080`).
- Ambos valores deben estar registrados en el cliente OAuth de Google Cloud en sus secciones correspondientes: `FRONTEND_ORIGIN` como **Origen JavaScript autorizado** y `GOOGLE_REDIRECT_URL` como **URI de redireccionamiento autorizada**.
- El proxy inverso debe enrutar `/api/v1/auth/google/callback` al backend y conservar las cabeceras `Set-Cookie` y `Location`.
- Añade el dominio público a `ALLOWED_HOSTS` del frontend.
- Variables orientativas cuando todo lo anterior esté desplegado:
  ```dotenv
  APP_ENV=production
  COOKIE_SECURE=true
  FRONTEND_ORIGIN=https://tu-dominio-publico.example
  GOOGLE_OAUTH_ENABLED=true
  GOOGLE_REDIRECT_URL=https://tu-dominio-publico.example/api/v1/auth/google/callback
  ```

Registra las URIs de producción en Google Cloud como URIs autorizadas adicionales sin eliminar las de desarrollo si sigues probando en local. `GOOGLE_REDIRECT_URL` debe ser siempre la URL pública que ve el navegador, nunca `backend:8080`, y el retorno posterior al login lo sigue gobernando `FRONTEND_ORIGIN`.

## 10. Comandos habituales

| Comando | Equivalente Docker | Descripción |
| --- | --- | --- |
| `make up` | `cp .env.example .env` (si falta) y `docker compose up -d --build` | Crea `.env` si no existe, construye imágenes y levanta los servicios |
| `make down` | `docker compose down` | Detiene y elimina los contenedores y la red; conserva el volumen de PostgreSQL |
| `make logs` | `docker compose logs -f` | Muestra los logs en tiempo real |
| `make reset` | `docker compose down -v && docker compose up -d --build` | **Elimina el volumen `postgres_data`** y vuelve a levantar todo desde cero |

Otros comandos útiles:

```bash
docker compose ps                    # estado de los servicios
docker compose up -d --build frontend  # reconstruir solo el frontend (p. ej. tras cambiar VITE_TURNSTILE_SITE_KEY)
docker compose up -d --build backend   # reconstruir solo el backend (p. ej. tras cambiar RESEND_API_KEY)
docker compose config                # validar la configuración de Compose
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml up -d  # levantar con puerto local para DBeaver
docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml port db 5432  # comprobar binding 127.0.0.1
```

> **Advertencia:** `make reset` ejecuta `docker compose down -v`, que borra el volumen persistente de PostgreSQL y, con él, todos los usuarios, sesiones y códigos OTP guardados. No lo uses como primer paso para resolver un error.

## 11. Desarrollo local sin contenedores (alternativa)

La ruta principal es Docker Compose. Esta sección es solo una alternativa para desarrollar el backend o el frontend por separado.

### Backend con Go

Requisitos: Go 1.25.0 y una instancia de PostgreSQL 17 accesible. El backend no lee `.env` por sí solo: las variables deben estar exportadas en tu entorno (o usar tu propio gestor de entorno).

```bash
cd backend
go mod download
go test ./...
# Exporta antes las variables necesarias, por ejemplo:
# export DATABASE_URL="postgres://gateway:gateway@localhost:5432/gateway?sslmode=disable"
# export PORT=8080
# export RESEND_API_KEY=dev_mock
# export OTP_SECRET="$(openssl rand -hex 32)"
# export TURNSTILE_ENABLED=false   # solo en desarrollo, si no usas un widget real
go run ./cmd/api
```

`DATABASE_URL` es obligatoria para que el backend conecte con PostgreSQL. El Compose base no publica el puerto `5432` de la base de datos al host; el overlay opcional `docker-compose.dbeaver.yml` publica solo `127.0.0.1:${POSTGRES_PORT:-5432}:5432` para DBeaver (ver «Conectar PostgreSQL desde DBeaver»). Para ejecutar `go run ./cmd/api` sin contenedores necesitas una PostgreSQL 17 local accesible. El backend aplica las migraciones automáticamente al arrancar.

### Frontend con Node.js

Requisitos: Node.js 22 y npm. Scripts disponibles en `frontend/package.json`: `dev`, `build` y `preview` (no hay script de tests).

```bash
cd frontend
npm install
# Para apuntar el proxy al backend nativo (por defecto apunta a http://backend:8080, que solo existe en Docker):
BACKEND_PROXY_TARGET=http://localhost:8080 npm run dev
```

- `BACKEND_PROXY_TARGET` permite cambiar el destino del proxy `/api/v1` en desarrollo nativo; por defecto es `http://backend:8080`.
- `ALLOWED_HOSTS` acepta una lista separada por comas de hosts permitidos por Vite; por defecto `localhost,127.0.0.1` (añade tu dominio público solo si lo despliegas).
- Para el widget real, exporta `VITE_TURNSTILE_SITE_KEY` en el entorno antes de `npm run dev` o crea un archivo de entorno de Vite en `frontend/` (no versionado).
- El frontend consume `/api/v1`; en desarrollo nativo el proxy de Vite reenvía al backend indicado por `BACKEND_PROXY_TARGET`.

## 12. Pruebas y solución de problemas

### Pruebas

Backend:

```bash
cd backend
go test ./...
go test -race ./...
```

También puedes ejecutar los tests dentro de un contenedor Go sin instalar Go en el host:

```bash
docker run --rm -v "$PWD/backend":/src -w /src golang:1.25-alpine go test ./...
```

La imagen del servicio `backend` es Alpine con el binario compilado y no incluye el toolchain de Go, por lo que `docker compose exec backend go test ./...` no está disponible.

Frontend (no hay script de tests unitarios; se valida con TypeScript y el build de producción):

```bash
cd frontend
npm install
npm run build
```

Validación de la configuración de Docker Compose:

```bash
docker compose config
```

### Problemas frecuentes

| Problema | Causa probable | Solución |
| --- | --- | --- |
| `Cannot connect to the Docker daemon` | Docker no está iniciado | Inicia Docker Desktop o el servicio `docker` y reintenta |
| El puerto `3000` u `8080` está ocupado | Otro proceso usa ese puerto | Cambia `FRONTEND_PORT` o `BACKEND_PORT` en `.env` y ejecuta `docker compose up -d` (el backend dentro del contenedor sigue en `8080`; el health check directo pasa a `http://localhost:BACKEND_PORT/api/v1/health`) |
| El backend no conecta con PostgreSQL | `db` no está sana o las credenciales cambiaron después de crear el volumen | Revisa `docker compose ps` y `docker compose logs backend`. Si cambiaste `POSTGRES_*` tras la primera inicialización, el volumen conserva las credenciales antiguas: aplica el cambio en la base (`ALTER USER`) o recrea el volumen con `docker compose down -v` (borra los datos) |
| No llega el correo o no aparece el OTP | `RESEND_API_KEY` sigue en `dev_mock` (no envía correo real) o falta configuración de Resend | Con `dev_mock`, lee el OTP en `docker compose logs -f backend`. Para envío real configura `RESEND_API_KEY`, dominio verificado y `RESEND_FROM_EMAIL` |
| Turnstile rechaza siempre el token | Se mezclaron claves de prueba y producción, el hostname no coincide con el widget, o con claves de prueba `siteverify` no devuelve `action` | Usa site key y secret key del mismo widget/entorno, añade el dominio al widget y a `ALLOWED_HOSTS`; en desarrollo local usa claves reales o `TURNSTILE_ENABLED=false` |
| Cambiaste `VITE_TURNSTILE_SITE_KEY` y el widget sigue con la clave antigua | La site key se incrusta al construir la imagen frontend | Reconstruye el frontend: `docker compose up -d --build frontend` |
| `No se pudo cargar la verificación de seguridad` o host bloqueado | El host usado no está en `ALLOWED_HOSTS` o no hay salida a `challenges.cloudflare.com` | Añade el host a `ALLOWED_HOSTS` en `.env` y reinicia el frontend; revisa la conexión del contenedor |
| La cookie de sesión no se guarda en local | `COOKIE_SECURE=true` con acceso por HTTP, o `APP_ENV=production` con configuración local | Usa `APP_ENV=development`, `FRONTEND_ORIGIN=http://localhost:3000` y `COOKIE_SECURE=false` en local; recrea el backend. En producción sirve la app por HTTPS con `COOKIE_SECURE=true` |
| Tras completar Google el navegador termina en `a-415.win` (o en otro dominio) | `FRONTEND_ORIGIN` en `.env` o en el contenedor apunta a `https://a-415.win`; el navegador vuelve allí, pero la cookie `auth_session` es host-only de `localhost` y no se envía | Para pruebas locales pon `FRONTEND_ORIGIN=http://localhost:3000`, `GOOGLE_REDIRECT_URL=http://localhost:3000/api/v1/auth/google/callback`, `APP_ENV=development`, `COOKIE_SECURE=false` y recrea el backend (`docker compose up -d --force-recreate backend`). Comprueba el entorno efectivo con el comando de diagnóstico. `ALLOWED_HOSTS` no causa esta redirección |
| El backend no arranca por configuración de `FRONTEND_ORIGIN` o cookies | `FRONTEND_ORIGIN` con ruta, query, fragmento, credenciales o esquema inválido; en producción HTTPS es obligatorio; o `COOKIE_SECURE=false` con `APP_ENV=production` | Usa solo un origen (`http://localhost:3000` en local), `COOKIE_SECURE=false` en desarrollo HTTP y `APP_ENV=production` + HTTPS + `COOKIE_SECURE=true` en producción. Revisa `docker compose logs backend` |
| DBeaver: `Test Connection` falla o `Connection refused` en `127.0.0.1:5432` | El stack se levantó sin el overlay de DBeaver, el puerto del host está ocupado o la base aún no está healthy | Comprueba que usas `docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml up -d --build`; revisa `docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml ps` y `docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml logs db`; verifica el binding con `docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml port db 5432` y que DBeaver use `127.0.0.1`, no `localhost` ni otro host |
| No puedo conectarme a `localhost:5432` sin overlay | El Compose base no publica PostgreSQL al host; solo el overlay lo publica en loopback | Usa `docker compose exec db psql -U gateway -d gateway` o levanta con `docker-compose.dbeaver.yml` y conecta a `127.0.0.1:${POSTGRES_PORT}`. No edites `docker-compose.yml` para exponerlo en `0.0.0.0` |
| El puerto `5432` está ocupado para DBeaver | Otro proceso local usa el puerto 5432 | Cambia `POSTGRES_PORT=5433` en `.env`, aplica `docker compose -f docker-compose.yml -f docker-compose.dbeaver.yml up -d` y usa el puerto 5433 en DBeaver. El puerto interno de PostgreSQL y `DATABASE_URL` siguen en `5432`/`db:5432` |
| DBeaver no autentica o no ve la base `gateway` | Credenciales, base o puerto del host distintos a los de `.env`, o SSL activado en local | Usa usuario/base de `POSTGRES_USER`/`POSTGRES_DB`, la contraseña de `POSTGRES_PASSWORD` en `.env`, SSL deshabilitado y el puerto de `POSTGRES_PORT`. Comprueba `ps` y los logs de `db` con ambos archivos `-f` |
| `make: command not found` | `make` no está instalado | Ejecuta los comandos `docker compose` equivalentes de la tabla de comandos habituales |
| Los tests del backend fallan al ejecutarlos con `docker compose exec backend go test` | La imagen runtime no incluye Go | Ejecuta `go test ./...` con Go 1.25 nativo o con el contenedor `golang:1.25-alpine` mostrado arriba |
| Google devuelve `redirect_uri_mismatch` | La URI de redireccionamiento de Google Cloud no coincide carácter por carácter con `GOOGLE_REDIRECT_URL` | Copia exactamente `http://localhost:3000/api/v1/auth/google/callback` (o la URL HTTPS real) en Google Cloud y en `GOOGLE_REDIRECT_URL`; revisa esquema, puerto, ruta y ausencia de barra final |
| Google devuelve `invalid_client` | Client ID/Secret incorrectos, cliente de otro proyecto o tipo de cliente distinto de «Aplicación web» | Revisa `GOOGLE_CLIENT_ID` y `GOOGLE_CLIENT_SECRET` en `.env`, que el cliente sea Web application y que el backend se haya recreado tras cambiarlos |
| Google rechaza el acceso de un usuario (`access_blocked` / cuenta no autorizada) | La app está en modo pruebas y la cuenta no está en Test users, o la audiencia no incluye al usuario | Añade la cuenta en Audience → Test users mientras esté en pruebas o publica/verifica la app según corresponda |
| El callback de Google no llega a Go (404 o lo atiende el frontend) | El proxy no entrega `/api/v1/auth/google/callback` al backend o `GOOGLE_REDIRECT_URL` apunta a un host/ruta incorrectos | Comprueba que Vite (o el proxy inverso) reenvía `/api/v1` a `backend:8080`; usa la URL pública con `/api/v1/auth/google/callback` y no una ruta de React |
| Las cookies no persisten tras el callback o hay `state` inválido | `COOKIE_SECURE=true` sobre HTTP, dominio distinto entre inicio y callback, cookies bloqueadas o más de 10 minutos entre inicio y callback | En local usa `COOKIE_SECURE=false` y `http://localhost:3000`; en producción usa HTTPS con `COOKIE_SECURE=true`. No mezcles `localhost` y otro host entre `/start` y el callback; repite el flujo desde el botón |
| `email_exists` al registrarse con OTP | Ya existe una identidad `email_otp` para ese correo normalizado | Inicia sesión con OTP. Una cuenta Google con el mismo correo no bloquea el registro OTP ni se vincula automáticamente |
| Error `user_not_found` al pedir OTP | El correo solo tiene cuenta Google, no una identidad `email_otp` | Regístrate con OTP si quieres una cuenta Passwordless independiente o continúa con Google; GATEWAY no resuelve cuentas por correo entre proveedores |
| El acceso con Google no aparece o `/api/v1/auth/providers` devuelve `google: false` | `GOOGLE_OAUTH_ENABLED=false` o faltan credenciales en el backend | Configura las cuatro variables `GOOGLE_*` en `.env` y recrea el backend (`docker compose up -d --force-recreate backend`). El flujo OTP funciona aunque Google esté desactivado |
| El backend no arranca tras activar Google | `GOOGLE_OAUTH_ENABLED=true` con `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` o `GOOGLE_REDIRECT_URL` ausentes o URL inválida | Completa las tres variables; la URL de callback debe ser absoluta `http`/`https` y sin fragmento. Revisa `docker compose logs backend` |

## 13. Seguridad de producción

Antes de exponer GATEWAY en producción:

- **No uses las credenciales predeterminadas de PostgreSQL** (`gateway`/`gateway`). Define una contraseña robusta y ten en cuenta que solo se aplica al inicializar un volumen nuevo.
- **Genera un `OTP_SECRET` aleatorio**, por ejemplo con `openssl rand -hex 32`, y no reutilices el placeholder de `.env.example`.
- Configura **`APP_ENV=production`**, **`COOKIE_SECURE=true`** y **`FRONTEND_ORIGIN`** con el origen HTTPS real (por ejemplo `https://tu-dominio.com`). El backend rechaza arrancar si en producción `FRONTEND_ORIGIN` no es HTTPS o `COOKIE_SECURE=false`.
- No uses `a-415.win` como origen ni callback hasta que el frontend, HTTPS y el proxy inverso estén realmente desplegados y operativos; hasta entonces todas las pruebas deben permanecer en `http://localhost:3000`.
- Usa **claves reales de Turnstile y Resend**; no uses las claves de prueba ni `TURNSTILE_ENABLED=false` en producción.
- Configura **`RESEND_FROM_EMAIL`** con una dirección de un dominio verificado en Resend; `onboarding@resend.dev` es solo para desarrollo.
- No uses **`RESEND_API_KEY=dev_mock`** en producción: escribe los OTP en los logs del backend.
- **No versiones `.env` ni publiques claves privadas** (`RESEND_API_KEY`, `TURNSTILE_SECRET_KEY`, `OTP_SECRET`, `GOOGLE_CLIENT_SECRET`, contraseñas). El repositorio incluye `.gitignore` para `.env`, pero verifica siempre `git status` antes de hacer commit.
- Publica el frontend detrás de un **proxy inverso con HTTPS** (Caddy, Nginx, Traefik o similar): el contenedor `frontend` sirve HTTP en el puerto `3000` y la cookie `Secure` requiere HTTPS. Añade tu dominio a `ALLOWED_HOSTS`.
- Para Google OAuth en producción: **HTTPS obligatorio**, `COOKIE_SECURE=true`, `GOOGLE_OAUTH_ENABLED=true`, secretos solo en `.env` del backend (nunca en el frontend, logs ni Git), `GOOGLE_REDIRECT_URL` idéntica a la URI autorizada en Google Cloud y scopes mínimos `openid email profile`. El backend no registra authorization codes, ID tokens, access/refresh tokens, `state`, `nonce` ni PKCE verifier; no añadas logs que los expongan. GATEWAY no guarda tokens de Google: solo verifica la identidad y emite su propia cookie `auth_session`.
- El puerto del backend está enlazado a `127.0.0.1` por defecto; no lo expongas públicamente sin TLS y las protecciones adecuadas.
- Ajusta el límite de intentos, el cooldown y la expiración del OTP según tus requisitos de seguridad si modificas la configuración del backend.
