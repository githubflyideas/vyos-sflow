<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="logotipo de vyos-sflow" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · **Español** · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: descarga, ejecuta y abre el panel" src="docs/images/vyos-sflow-quickstart.gif" />

Análisis local de tráfico sFlow para VyOS y Linux. Consulta el ancho de banda, los hosts con más tráfico y los registros de flujo recientes en tu navegador o por SSH.

**▶ [Prueba la demo en vivo (solo lectura, tráfico simulado)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Inicio rápido](#inicio-rápido) · [Más ajustes](#más-ajustes) · [Vista en terminal](#vista-temporal-en-terminal-tui) · [Capturas de pantalla](#capturas-de-pantalla) · [Manual de usuario](docs/MANUAL.md) · [Instalación como servicio](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — si vyos-sflow te resulta útil, puedes apoyar el proyecto aquí.

| Función | Detalles |
| --- | --- |
| Web | Ancho de banda, tráfico de interfaces desde los propios contadores del dispositivo, clasificaciones de clientes/servidores y registros de flujo; cinco temas de claro a oscuro |
| TUI | Un comando para una vista temporal por SSH |
| History | Registros de flujo de 2 días (48 horas); menos cuando el disco escasea. Clasificaciones por host, aplicación, protocolo para cada uno de los días de hace 2 a 7 días cuando configuras `retention-days`, y totales por hora por servicio de puerto durante 120 días. Los resúmenes que los respaldan tienen un tamaño limitado, de modo que la base de datos no puede llenar el disco. Almacenado con DuckDB™ |
| Texto de la UI | 15 idiomas de interfaz |
| Compilación | Linux amd64, incluido VyOS |

## Inicio rápido

¿Nuevo por aquí? Estos tres pasos son todo lo que necesitas. Todo lo demás en esta página es opcional y está debajo de la línea.

### 1. Activa el muestreo de tráfico

Conéctate al router por SSH. Sustituye `eth0` por la interfaz que quieres supervisar y `ROUTER_IP` por la dirección IPv4 de esa interfaz. Encuéntrala con `ip -4 addr show dev eth0`. Omite este paso si sFlow ya envía a `127.0.0.1:6343`.

```sh
configure
set system sflow interface eth0
set system sflow agent-address ROUTER_IP
set system sflow sampling-rate 1000
set system sflow polling 30
set system sflow server 127.0.0.1 port 6343
commit
save
exit
```

### 2. Descarga y ejecuta

En un directorio con permiso de escritura en el router:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

En la solicitud de dirección web, las direcciones LAN de este router se listan primero: escribe el número de una para abrir el panel desde tu red. Pulsa **Enter** para mantenerlo solo en esta máquina (`127.0.0.1`); elige `0.0.0.0` solo si realmente quieres todas las interfaces. Sin terminal (scripts, tuberías) no hay solicitud y la UI web permanece en `127.0.0.1`.

Al arrancar pregunta dos veces: esa era la dirección web. La segunda es la dirección sFlow: pulsa **Enter** sin más, porque el sFlow de este router va a `127.0.0.1`. Elige ahí la IP LAN solo si otro dispositivo envía sFlow a esta máquina.

¿Quieres que la página History clasifique cada día de hace 2 a 7 días? Ejecuta `./vyos-sflow serve -retention-days 7` en lugar de `./vyos-sflow serve` (cualquiera de 3 a 7; consulta [Días de History](#cuántos-días-clasifica-la-página-history)).

### 3. Abre el panel

Abre **`http://ROUTER_IP:8066`** en tu navegador, usando la IP que escribiste. Si la página no se abre, revisa el cortafuegos de VyOS: permite TCP 8066 (web) y UDP 6343 (sFlow) hacia el propio router. Si mantuviste `127.0.0.1`, abre primero un túnel SSH en tu ordenador con `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`, luego abre `http://127.0.0.1:8066`. Inicia sesión con **`admin` / `tryvyossflow66`**, cambia la contraseña y luego abre **Overview** o **Top**. Los gráficos se llenan a medida que llega el tráfico muestreado; **Sources** ayuda a diagnosticar un gráfico vacío.

Eso es todo: ahora tienes gráficos de tráfico, los principales clientes y servidores, y registros de flujo. Mantén la terminal abierta mientras se ejecuta; pulsa `Ctrl+C` para detenerlo.

---

## Más ajustes

Para cuando quieres más que el inicio rápido: cuánto tiempo se guarda el historial, detener y reiniciar, seguridad y Docker.

### Detener y reiniciar, dónde viven los datos

**Detener y reiniciar:** mantén esta terminal o sesión SSH abierta mientras se ejecuta. Pulsa `Ctrl+C` para detenerlo; ejecuta `./vyos-sflow serve` desde el mismo directorio para continuar. Las cuentas y el historial se guardan en `./vyso_sflow_data` — conserva esta carpeta. (La ortografía `vyso` es histórica y se mantiene a propósito para que los datos existentes se encuentren después de una actualización.)

> [!WARNING]
> La UI web (TCP `8066`) escucha en `127.0.0.1` a menos que elijas una dirección en la solicitud o con `-addr`/`VYOS_SFLOW_ADDR`. sFlow UDP `6343` escucha en todas las interfaces para que un router en otro host pueda llegar a él; cuando el exportador es este router, usa `-listen 127.0.0.1:6343`; en caso contrario, restringe UDP con tu cortafuegos. sFlow se toma de **un dispositivo**: la primera dirección que lo envía (`127.0.0.1` para este mismo router). Los datagramas de cualquier otra dirección se descartan y se cuentan en la página Sources. Para cambiar a otro dispositivo, usa **Accept another UDP source** en la página Data cleanup. El lugar nunca se libera por sí solo: si la fuente aceptada permanece en silencio durante más de una hora mientras se rechazan otras fuentes, las páginas avisan de ello en lugar de dejar la recopilación muerta en silencio. Cambia la contraseña predeterminada antes de exponer la UI web en cualquier sitio. HTTP no está cifrado; [TLS es opcional](docs/VYOS.md). Las versiones hasta la 1.2.5 vinculaban la UI web a todas las interfaces de forma predeterminada; consulta el [registro de cambios](CHANGELOG.md).

### Cuántos días clasifica la página History

Los registros de flujo siempre se guardan 2 días (48 horas). La página History también puede clasificar hosts, aplicaciones, protocolos para cada uno de los días de hace 2 a 7 días; configura `retention-days` con cuántos días atrás quieres, de 3 a 7. El valor predeterminado es 2, que no muestra pestañas de días. El número es la pestaña más antigua: 5 da los días de hace 2, 3, 4 y 5 días. Los totales por hora que lo respaldan son pequeños: unas pocas filas por host, aplicación, protocolo cada hora, no una por flujo. Hoy y ayer siempre se clasifican por defecto.

**Ejecutar el binario directamente** (paso 2 anterior), 7 días atrás:

```sh
./vyos-sflow serve -retention-days 7
```

**Instalado como servicio** ([docs/VYOS.md](docs/VYOS.md)): en `/config/vyos-sflow/service.env`, cambia `VYOS_SFLOW_RETENTION_DAYS=2` por `VYOS_SFLOW_RETENTION_DAYS=7` (añade la línea si tu archivo no la tiene) y luego ejecuta `sudo systemctl restart vyos-sflow.service`.

**Docker:** añade `-e VYOS_SFLOW_RETENTION_DAYS=7`, como en el segundo comando de [Ejecutar con Docker](#ejecutar-con-docker).

Aumentar el número más tarde conserva todo. Reducirlo elimina las clasificaciones más antiguas que el nuevo número, por lo que pide `-accept-48h-retention` (o `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) una vez; haz primero una copia de seguridad del directorio de datos.

### Ejecutar con Docker

La imagen oficial del contenedor se publica en GitHub Container Registry. Ejecuta el mismo binario estático de Linux amd64, con las cuentas y el historial guardados en un volumen con nombre para que sobrevivan a la sustitución del contenedor.

**2 días de detalle de flujo (48 horas), el valor predeterminado:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**clasificaciones día a día en la página History**, aquí para 7 días atrás. La única diferencia es la línea `VYOS_SFLOW_RETENTION_DAYS=7` (cualquiera de 3 a 7); los registros de flujo permanecen en 48 horas:

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  -e VYOS_SFLOW_RETENTION_DAYS=7 \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

Ejecuta uno de los dos. Solo se aceptan de 2 a 7. Para cambiar un contenedor existente, elimínalo (`docker rm -f vyos-sflow`) y ejecuta el otro comando con el mismo volumen: pasar a más días conserva todo; pasar a menos días necesita también `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, porque las clasificaciones por hora de más de 2 días se eliminan entonces para siempre (haz primero una copia de seguridad del volumen).

Abre `http://HOST_IP:8066` e inicia sesión como `admin` con la contraseña que configuraste. La contraseña necesita al menos 12 caracteres y solo se aplica a un volumen nuevo; un volumen existente conserva sus cuentas. Apunta el sFlow de tu router a UDP 6343 en el host; el primer dispositivo que envía es el único aceptado. La base de datos está integrada en el volumen de datos, así que no hay ningún servidor de base de datos separado que instalar o ejecutar. Fija una versión en lugar de `latest` si lo prefieres, por ejemplo `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Vista temporal en terminal (TUI)

Para echar un vistazo rápido por SSH, ejecuta un comando:

```sh
./vyos-sflow tui
```

- **Ningún servicio local en ejecución:** inicia un recopilador sFlow temporal y abre el panel en terminal. No se necesita ningún comando `serve` separado, navegador ni instalación de servicio.
- **Servicio local ya en ejecución:** se conecta a él usando sus credenciales locales en lugar de iniciar un segundo recopilador. Un servicio cuenta como en ejecución cuando el directorio de datos (`./vyso_sflow_data`, o `VYOS_SFLOW_DATA`) contiene la dirección que el servicio escribió al inicio y esa dirección responde, o cuando algo escucha en `127.0.0.1:8066`. `-data`, `-url` siempre se conectan a un servicio existente.
- **Salir con `q` o `Ctrl+C`:** cierra la TUI y cualquier recopilador temporal que haya iniciado. Un servicio existente sigue en ejecución.

El historial de la TUI independiente dura solo esa sesión. Sus datos temporales se eliminan al salir; las cuentas existentes y `./vyso_sflow_data` no se borran. Sigue usando `serve` o el servicio del sistema opcional cuando quieras recopilación continua e historial persistente.

Pulsa `?` para la ayuda de teclado. La vista en terminal se ejecuta en el propio router, por SSH, y se conecta al servicio allí con el propio token del servicio; `-data DIR` nombra el directorio de datos del servicio cuando no es el predeterminado. Desde otra máquina, usa la página web. Las opciones de conexión explícitas nunca inician un recopilador de sustitución si la conexión falla.

### API para scripts

Todo lo que muestran las páginas es también una API JSON bajo `/api/v1` (la ortografía anterior `/api` de cada ruta sigue funcionando). Ningún ajuste la activa: en el primer inicio el servicio escribe dos tokens de API en el directorio de datos, `api-token` (lectura y escritura) y `api-token-readonly` (solo lectura, para entregar a un sistema de supervisión). Envía uno como token bearer:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

El token de solo lectura solo puede leer; las llamadas de administrador permanecen cerradas para él. La descripción completa se sirve en `/api/v1/openapi.json` y se guarda en [docs/openapi.json](docs/openapi.json); el [manual](docs/MANUAL.md) tiene los detalles.

## Leer las cifras

| Vista | Qué significan las cifras |
| --- | --- |
| Overview | Los indicadores superiores cubren todo el tráfico en el intervalo seleccionado. Los minutos sin datos registrados se dejan como huecos en el gráfico, no se dibujan como cero, y los totales de un periodo con tales minutos se marcan como *partial data*. Las direcciones de entrada/salida del gráfico son relativas al exportador y la interfaz mostrados, no automáticamente un enlace WAN. El tráfico de interfaz procede de los propios contadores de interfaz del dispositivo (los mismos valores que lee SNMP). |
| TOP | Los 33 principales clientes y los 33 principales servidores son dos perspectivas del mismo tráfico. Los roles se infieren; no sumes las dos listas. El total de todo el tráfico también incluye entradas fuera de la clasificación. |
| Registros de flujo | Los registros más recientes primero, 100 por página, en un máximo de 24 horas, incluso con una selección global de 48 horas. La página muestra la ventana efectiva. El multiplicador estimado es la tasa de muestreo efectiva medida; no es la proporción de muestreo configurada en el router. |
| Diagnósticos | La conciliación de interfaces compara los propios contadores de cada interfaz con lo que suman las muestras; una dirección muy lejos del 100% normalmente no se muestrea en el dispositivo. |

## Capturas de pantalla

Estas capturas muestran la aplicación en ejecución, en lugar de maquetas de la UI.

### Panel web

Captura nativa en VyOS de la v1.2.9: el propio sFlow del router muestrea descargas reales a 1 de cada 1000, en una ISO en vivo rolling de VyOS 2026.10.30 en una VM. Nada está simulado ni editado; la VM pierde algunos paquetes sFlow al recibirlos, lo que informa la página de diagnósticos.

![Overview en VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Ver clasificaciones de clientes/servidores, registros de flujo y conciliación de interfaces</summary>

**Clasificaciones de clientes y servidores**

![Principales hosts con tráfico TOP en VyOS](docs/images/screenshots/vyos/web-top.png)

**Registros de flujo recientes**

![Registros de flujo en VyOS](docs/images/screenshots/vyos/web-records.png)

**Conciliación de interfaces**

![Diagnósticos con conciliación de interfaces en VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### UI en terminal

Una terminal Linux real ejecutando la v1.2.9 con sFlow sintético enviado al recopilador:

![UI en terminal que muestra los principales hosts Top](docs/images/screenshots/v1.2.9/tui-top.png)

## Configuración opcional

¿Quieres inicio automático? [Instala como servicio](docs/VYOS.md). En caso contrario, sigue ejecutando el ejecutable directamente.

[Configuración](docs/VYOS.md) · [Manual de usuario](docs/MANUAL.md) · [Compatibilidad y validación](docs/VALIDATION.md) · [Seguridad y verificar una descarga](SECURITY.md)

## Hoja de ruta

- Reescritura en Rust — programada.

## Licencia y marcas comerciales

vyos-sflow está licenciado bajo la **[Apache License 2.0](LICENSE)**. Conserva el archivo [NOTICE](NOTICE) con las redistribuciones. vyos-sflow deriva de [Traffic66](https://github.com/githubflyideas/traffic66) del mismo titular de derechos de autor; los archivos de licencia heredados de Traffic66 en commits anteriores han sido sustituidos por Apache-2.0. [upstream-manifest.json](upstream-manifest.json) es un registro histórico de procedencia de los archivos upstream en el momento de la derivación, incluidos esos antiguos archivos de licencia; sus hashes se dejan intencionadamente sin cambios.

La licencia no concede derechos de marca comercial. Los nombres "vyos-sflow" y "Traffic66" y el logotipo del proyecto están reservados; consulta [TRADEMARKS.md](TRADEMARKS.md). Las licencias y avisos de terceros se enumeran en [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB es una marca comercial de DuckDB Foundation.** Este proyecto usa DuckDB como su base de datos integrada. No es un producto oficial de DuckDB y no está afiliado a DuckDB Foundation, ni patrocinado ni respaldado por ella. DuckDB se distribuye bajo la licencia MIT; las licencias de software no conceden derechos sobre las marcas comerciales o logotipos de DuckDB.
