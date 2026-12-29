# BRIEF: skipproof

> **Prove which CI jobs you can skip, before you skip them.**
>
> Este documento es el prompt inicial para Claude Code. Léelo entero junto con `AGENTS.md` antes de escribir nada.
> El brief está en español para Albert. **Todo lo que se publique en el repo va en inglés**: código, README, commits, PRs y documentos ODD.

---

## 0. Instrucciones para ti, Claude Code

Eres el orquestador de este proyecto. Trabajas con **ODD** (Organic Driven Development) y **RDD** (Receipt-Driven Development) de gentle-ai, y con las reglas de `AGENTS.md`.

Orden de arranque:

1. Lee `BRIEF.md` y `AGENTS.md` completos.
2. Conecta el repo (sección 1) y comprueba que puedes hacer push.
3. Comprueba gentle-ai (sección 2).
4. Ejecuta el hito M0 (sección 9). No empieces M1 hasta cerrarlo.
5. Sigue con los hitos en orden, sin pedir permiso entre tareas. Para solo en los casos de la sección 3.

---

## 1. Conectar el repo

Albert crea el repo vacío en GitHub y te da la URL. Nombre previsto: `github.com/aam9063/skipproof`.

1. Mira el estado: `git status`, `git remote -v`, `gh auth status`.
2. Si `gh` no está autenticado, para y pide a Albert que ejecute `gh auth login`. No pidas tokens ni los escribas en ningún archivo.
3. Si no hay remoto y Albert no te ha dado la URL, pídesela. No la supongas.
4. Conecta:

```bash
git init -b main            # solo si aún no es un repo git
git remote add origin <REPO_URL>
git fetch origin
```

5. Si el remoto ya tiene commits (README o licencia creados desde la web), parte de ellos con `git pull origin main`. Nunca uses `--force`.
6. Primer commit en `main`: `BRIEF.md`, `AGENTS.md`, `CLAUDE.md` (con una sola línea: `@AGENTS.md`), `LICENSE` (MIT) y `.gitignore`. Antes de subirlo, comprueba que no hay secretos.
7. Crea `dev` desde `main` y sube ambas:

```bash
git push -u origin main
git switch -c dev
git push -u origin dev
```

8. Protege `main` si el plan de GitHub lo permite: PR obligatoria y sin force push. Si no lo permite, dilo y sigue.

### Flujo de Git

```
main  <-  dev  <-  feat/... | fix/... | chore/... | docs/...
```

- Cada tarea sale de `dev` en su propia rama. Haz commit y push al cerrar cada unidad de trabajo, sin acumular cambios en local.
- Abre tú la PR a `dev`. Puedes mergearla con el CI en verde, la evidencia de verificación adjunta y RDD resuelto.
- **La PR de `dev` a `main` la abres tú, pero la mergea siempre Albert a mano.**
- Conventional Commits. Sin force push a `main` ni a `dev`.

---

## 2. gentle-ai: ODD y RDD

Comprobación inicial:

```bash
gentle-ai doctor
gentle-ai sync --dry-run
```

Si tras una actualización los comandos de review fallan, ejecuta `gentle-ai sync`. Si algo de esta sección no coincide con la versión instalada, **manda la documentación de esa versión**: <https://github.com/Gentleman-Programming/gentle-ai/blob/main/docs/usage.md>. SDD está retirado: no lo uses.

### ODD

- Lo pequeño y ya entendido se hace directo, sin documento.
- Lo sustancial tiene un único documento en `odd/tasks/<feature-name>.md`, creado **antes** de tocar código: cabecera, `## Specs` (`S#`), `## Tasks` y `## Log`. En `L1` va la petición original literal.
- Mantén sincronizada la copia de Engram y comprueba ambas al terminar.
- Orden: autorizar, explorar, resolver dudas, clasificar, registrar, implementar tarea a tarea y cerrar.
- Test primero cuando haya un resultado esperado claro: RED, GREEN, REFACTOR.
- Unidades de trabajo de unas 400 líneas como orientación.

### RDD

- Tras cada commit cerrado:

```bash
gentle-ai review assess --cwd . --agent claude-code --base-ref <último límite revisado> --committed-only --json
```

- Si `review_due` es `true`, ejecuta `next_transition.command` tal cual lo devuelve y sigue las transiciones.
- El consentimiento que pida la review lo da Albert. No lo concedas en su nombre.
- Un fallo al evaluar no significa riesgo bajo.
- Trata siempre como riesgo alto: la función de decisión, el almacén de registros y cualquier cosa que afecte a la confianza entre PRs y `main`.

---

## 3. Cuándo parar y preguntar

Solo en estos casos:

- Credenciales, permisos o la URL del repo.
- Una acción irreversible o pública: publicar una release, el Marketplace, npm o abrir PRs e issues en repos ajenos.
- Un cambio en la promesa del producto o en las reglas de seguridad de la sección 7.
- Se cumple un criterio de abandono de la sección 9.

Todo lo demás lo decides tú y lo dejas anotado en el `## Log` del documento ODD.

---

## 4. El problema

Una PR que toca tres archivos suele ejecutar el CI entero. La solución habitual es escribir filtros de rutas a mano, y eso tiene dos fallos:

- **Nadie sabe si son correctos.** Un filtro que se deja un archivo hace que un job no corra cuando debía.
- **Nadie sabe cuánto ahorran** hasta que están puestos.

Hay equipos que ya se construyen esto por su cuenta, repo a repo:

- [genomeOS #470](https://github.com/genomeOS/genomeOS/pull/470): trazó los archivos que abre su suite y comprobó la regla contra 40 PRs. 13 se habrían saltado el job, unos 660 minutos de runner.
- [infrahub #12301](https://github.com/opsmill/infrahub/pull/12301): repasó 50 PRs y calculó unos 266 minutos de runner evitables.
- [lq-ai #1057](https://github.com/LegalQuants/lq-ai/pull/1057): en 250 cambios, 226 se habrían saltado al menos un job.
- [dunezone #1924](https://github.com/ndelangen/dunezone/issues/1924): sobre 300 PRs, la reutilización va del 3 % al 71 % según el job.

Dos conclusiones. La necesidad es real y se resuelve con scripts propios. Y **el ahorro varía muchísimo entre repos y jobs**, así que medir antes de activar es parte del producto, no un extra.

---

## 5. Qué existe ya

Búsqueda hecha el 29 de diciembre de 2026.

| Herramienta | Qué hace | Qué nos deja libre |
|---|---|---|
| [Click CI](https://github.com/grapefruit0205/click/pull/159) | Action + CLI. Ejecuta el comando con `strace` y lo salta si sus entradas no han cambiado. **Es el más parecido** | Medir el ahorro con tus PRs pasadas antes de activarlo |
| [besmiralia/skiptrace](https://github.com/besmiralia/skiptrace) | Traza comandos de test y salta los que no han cambiado | Igual que el anterior |
| [thulite-ai/skiptrace](https://github.com/thulite-ai/skiptrace) | Audita filtros de rutas con `strace`. Declara que sus observaciones no autorizan a saltar jobs | Decidir y medir |
| [supersonic-ci](https://github.com/stickerdaniel/supersonic-ci) | Salta jobs por hash de entradas, declaradas a mano | Descubrir las entradas |
| [skip-duplicate-actions](https://github.com/fkirc/skip-duplicate-actions) | Salta ejecuciones duplicadas o por rutas escritas a mano | Descubrir las entradas |
| [Vite Task](https://viteplus.dev/guide/automatic-data-tracking) | Caché con seguimiento automático de archivos dentro de Vite+. Reutilizarla en CI es experimental | Cualquier stack, sin cambiar de task runner |
| [DiffCI](https://diffci.com/) | Selección de tests con informes de ahorro y fallos no detectados | Jobs completos y cualquier lenguaje |
| [gha-doctor](https://github.com/linnea-bakshi/gha-doctor), [FastCI](https://fastci.jfrog.com/) | Diagnóstico de lentitud y coste | No compiten: son complementarias |
| Nx, Turborepo, Bazel | Caché y ejecución de lo afectado | Exigen adoptar su sistema |

**Lectura honesta:** trazar con `strace` y saltar lo que no ha cambiado **ya está inventado**. No lo vendas como novedad. No se han podido leer a fondo Click CI ni thulite-ai/skiptrace, solo sus descripciones: M0 lo resuelve.

### Nuestro hueco

> **La evidencia va primero.** Con tus propias PRs pasadas, skipproof te enseña cuánto habrías esperado de menos y qué fallos se te habrían escapado. Solo después, si te convence, lo activas.

Lo que nos define, en conjunto:

1. **Backtest** sobre las últimas N PRs, con los resultados reales de sus jobs.
2. **Tiempo de espera real**, no suma de minutos de runner. Saltarse un job que corría en paralelo con otro más largo no acorta nada, y hay que decirlo.
3. **Decisión antes de arrancar el job**, para ahorrarse también el checkout y la instalación.
4. **Explicación** de cada decisión con el archivo concreto que la causó.
5. **Cualquier lenguaje**, sin cambiar de herramienta de build.

---

## 6. Cómo funciona

### Comandos

| Comando | Qué hace |
|---|---|
| `skipproof trace --job <id> -- <cmd>` | Ejecuta el comando trazado, conserva su código de salida y guarda lo observado |
| `skipproof record` | Une las observaciones de un job en verde en un registro con los hashes de sus entradas |
| `skipproof backtest --prs 50` | Simula las decisiones sobre PRs pasadas y genera el informe |
| `skipproof decide --base <sha> --head <sha>` | Devuelve `run` o `skip` por job, con el motivo |
| `skipproof explain <job>` | Muestra por qué un job corre o se salta, y qué archivos lo activan |
| `skipproof doctor` | Comprueba entorno, permisos y configuración |

Todos aceptan `--json` con un esquema versionado.

### Los tres tipos de observación

Este es el punto de diseño más importante. Se comprobó con una prueba real: `node --test` en la raíz **lista** `docs/` y `web/`, pero no lee sus archivos. Un filtro de rutas no puede expresar esa diferencia.

| Tipo | Ejemplo | Cuándo se invalida |
|---|---|---|
| **Contenido** | Abre `shared/m.js` | Cambia el blob del archivo |
| **Listado** | Recorre `docs/` | Se añade, borra o renombra una entrada. Editar un archivo existente **no** invalida |
| **Ausencia** | Busca `api/package.json` y no existe | Se crea ese archivo |

Un simple `stat` de un archivo existente cuenta como existencia y tipo, no como contenido.

### Regla de decisión

Un registro dice: "el job J pasó en `main` con estas entradas y estos hashes". En una PR:

- Si **todas** las entradas registradas coinciden con las del commit que se va a probar, el resultado se reutiliza: `skip`.
- En **cualquier** otro caso: `run`.

Las comparaciones usan los blobs de git (`git ls-tree`), así que decidir no necesita instalar nada. En eventos `pull_request` se evalúa el commit de merge, no solo la rama.

### Arquitectura en GitHub Actions

```
push a main  ->  jobs completos, siempre, con trace  ->  record
pull_request ->  job "skipproof" (decide, segundos)  ->  jobs con `if:` según la decisión
```

- El salto se hace con `if:` **a nivel de job**. Un job saltado por condición cuenta como correcto en los checks obligatorios. Un workflow filtrado con `paths:` puede dejarlos pendientes. Ver la [documentación de GitHub](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks).
- Almacén de registros: caché de Actions escrita solo desde la rama por defecto. Interfaz pequeña para poder cambiarlo.

### Stack

- **Go**, un solo binario, módulo `github.com/aam9063/skipproof`.
- `strace -f --seccomp-bpf` como primer backend, detrás de una interfaz. eBPF queda para más adelante.
- Action compuesta que descarga el binario y verifica su checksum.
- Solo Linux para trazar. `backtest`, `decide` y `explain` deben funcionar también en macOS y Windows.
- **Si Albert trabaja en Windows**, desarrolla y prueba el trazado en WSL2 o Docker, y confírmalo en `ubuntu-latest`.

---

## 7. Reglas de seguridad (no negociables)

**Ante la duda, se ejecuta.** Un salto incorrecto es el peor fallo posible de este producto.

1. `main` ejecuta siempre todo.
2. Solo se saltan los jobs incluidos expresamente en la configuración. Los de deploy, release y seguridad, nunca.
3. Los registros solo se escriben desde la rama por defecto y con el job en verde. Una PR, y menos desde un fork, no puede crear registros que usen otras.
4. El archivo del workflow, las actions locales y la configuración de skipproof son siempre entradas de todos los jobs.
5. Son **no reutilizables**, con motivo visible, los jobs en los que se detecte:
   - Conexión de red fuera de loopback en un paso que no esté marcado como `setup`.
   - Conexión a un puerto local (loopback) o a un socket Unix que el propio job no haya abierto.
   - Conexión al socket de Docker: lo que lee el daemon no aparece en la traza.
   - Uso de `io_uring`, que permite abrir archivos sin pasar por las llamadas que trazamos.
   - Lectura de un archivo no versionado dentro del workspace que ningún paso trazado del job haya creado. Lo que está fuera del workspace queda cubierto por la imagen del runner, que forma parte de la clave del registro (regla 7).
   - Traza incompleta o que no se pueda interpretar.
6. `node_modules` y similares se justifican por el lockfile, y solo si el paso `setup` se ha trazado o declarado.
7. Los registros caducan (7 días por defecto) e incluyen sistema, arquitectura, imagen del runner y las variables de entorno declaradas. Guarda hashes, nunca valores de variables ni secretos.
8. Trazar con las cachés de las herramientas en frío: una caché de `tsc` o ESLint oculta lecturas reales.
9. Modo por defecto: **`shadow`**. Predice y comenta, pero no salta nada. `enforce` se activa a mano.
10. En `enforce`, un porcentaje configurable de los saltos se ejecuta igualmente para detectar errores.

---

## 8. El informe del backtest

Es la pieza que se enseña y se comparte. Ejemplo de formato, **con cifras inventadas**:

```
skipproof backtest   owner/repo   last 50 merged PRs

PR wait (p50)     14m 20s  ->  6m 05s
PR wait (p90)     19m 10s  ->  17m 40s
Runner minutes    2,310    ->  1,040

Jobs that would have been skipped: 94 of 200
Failures that would have been missed: 1 suspected
  PR #231  e2e   failed, then passed on re-run of the same commit (likely flaky)

Could not evaluate: 6 PRs (logs or commits unavailable)
```

Requisitos:

- Espera real a partir de las marcas de tiempo y las dependencias entre jobs. Incluye el coste del job `skipproof`.
- Cada fallo no detectado se clasifica: probablemente inestable, ya fallaba en la base o **sin explicar**. Los sin explicar salen destacados.
- Explica su límite: usa la traza actual para juzgar PRs antiguas, así que es una estimación. Nunca digas "seguro al 100 %".
- Muestra también los resultados malos. "Este repo ahorraría un 4 %, no te compensa" es una respuesta válida y útil.
- Salidas: terminal, Markdown, JSON y un HTML autocontenido.

---

## 9. Hitos

Cada hito es una o varias features ODD. No se cierra sin evidencia de haberlo ejecutado.

### M0. Validar y preparar
- Lee el código y las limitaciones de Click CI, los dos skiptrace, Vite Task y DiffCI. Resultado en `docs/prior-art.md`, con enlaces y fecha.
- Confirma que nadie ofrece ya el backtest sobre PRs junto con el salto a nivel de job. **Si existe, para y avisa a Albert** con alternativas.
- Confirma el nombre. El 29 de diciembre `skipproof` estaba libre en npm, en PyPI y como nombre de repo en GitHub. Falta comprobar el Marketplace.
- Esqueleto en Go, `Makefile`, lint, límites de imports y CI propio.
- **Hecho cuando:** `make check` pasa en local y en GitHub Actions.

### M1. Trazado fiable
- `trace` y `doctor`. Repos de prueba en Node, Python y Go.
- Casos obligatorios: subprocesos, rutas relativas a un descriptor, enlaces simbólicos, renombrados, archivos creados y luego leídos, ausencias, listados, código de salida y señales.
- **Hecho cuando:** para cada repo de prueba, modificar cualquier entrada registrada cambia la decisión a `run`, y los tres tipos de observación tienen tests. Documenta cuánto ralentiza el trazado.

### M2. Decisión
- Función pura de decisión, `record`, `decide` y `explain`.
- Tests de propiedades: ningún cambio en una entrada registrada puede dar `skip`.
- **Hecho cuando:** toda regla de la sección 7 tiene al menos un test que falla si se elimina.

### M3. Backtest (aquí se decide si seguimos)
- `backtest` con la API de GitHub: paginación, límites de peticiones y caché local.
- Pruébalo en al menos 2 repos de Albert y 3 repos públicos con CI de varios jobs. Sin abrir issues ni PRs en ellos.
- **Criterios de abandono o cambio de rumbo.** Para y preséntale los datos a Albert si:
  - ningún repo baja al menos un 20 % la mediana de espera, o
  - aparece un fallo no detectado sin explicar que las reglas no puedan evitar.

### M4. GitHub Action
- Action con modos `shadow` y `enforce`, comentario único en la PR que se actualiza y resumen del job.
- skipproof se usa en su propio CI desde aquí, en `shadow`.
- **Hecho cuando:** hay PRs reales con el comentario correcto, y se ha comprobado un salto en `enforce` con un check obligatorio en un repo de prueba.

### M5. Lanzamiento
- README, releases con checksums, publicación en el Marketplace (la aprueba Albert) y guía de cinco minutos.
- Landing mínima solo si aporta algo sobre el README.

### Fuera del MVP
Selección de tests individuales, GitLab y Azure DevOps, eBPF, panel web, SaaS, optimizar YAML y funciones con IA. Mantén aislado lo específico de GitHub para que Azure DevOps sea posible después.

---

## 10. Presentación pública

- **Mensaje:** "Prove which CI jobs you can skip, before you skip them."
- El README abre con un informe real de backtest y su comando. Después, instalación, límites y comparación.
- Sección **"Prior art"** que reconoce a Click CI, skiptrace y Vite Task, y explica la diferencia sin menospreciarlos.
- Todas las cifras publicadas llevan repo, fecha y comando para reproducirlas.
- Guarda durante el desarrollo material para que Albert lo cuente: decisiones, fallos encontrados, antes y después. Va en `docs/build-log.md`.
- Ángulo para sus artículos: "La idea ya existía. Lo que faltaba era demostrar si te compensa".

---

## 11. Primera respuesta que espero de ti

1. Estado del repo, de `gh` y de gentle-ai.
2. Confirmación de que `main` y `dev` están subidas.
3. El documento ODD de M0 creado, con sus specs y tareas.
4. Lo que veas mal planteado en este brief, con tu propuesta.

Después empieza M0 sin esperar confirmación, salvo que algo encaje en la sección 3.
