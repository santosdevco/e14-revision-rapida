# e14 — Visor de actas E14 para jurados virtuales

**El objetivo es simple: revisar actas E14 20 veces más rápido que en la plataforma oficial.**

En la plataforma de la Registraduría cualquier E14 se puede encontrar, pero hacerlo a escala — revisar cientos de actas de un municipio o departamento — es lento: hay que navegar manualmente por municipio, zona, puesto, mesa, esperar que cargue cada PDF, y no hay forma de marcar nada.

Con esta herramienta descargas todas las actas de una vez y las revisas en tu computador con las flechas del teclado, una acta por segundo. Lo que tomaría un día entero en la plataforma toma minutos aquí.

---

## Descarga

Ve a la sección **[Releases](https://github.com/santosdevco/e14-escrutinio/releases/latest)** y descarga el archivo según tu sistema:

| Sistema | Archivo a descargar |
|---|---|
| **Windows** | `e14-windows.exe` |
| **Mac (Intel)** | `e14-mac-intel` |
| **Mac (M1 / M2 / M3)** | `e14-mac-m1` |
| **Linux** | `e14-linux` |

> **Windows:** Al abrir el archivo por primera vez, Windows puede mostrar una advertencia de seguridad.
> Haz clic en **"Más información"** → **"Ejecutar de todas formas"**.

> **Mac:** Abre una Terminal y ejecuta `chmod +x e14-mac-intel` (o `e14-mac-m1`) antes de usarlo.

Renombra el archivo a `e14` (o `e14.exe` en Windows) para que los comandos de esta guía funcionen exactamente como se muestran.

---

## Uso básico

Abre una **Terminal** (en Windows: busca "CMD" o "PowerShell") en la carpeta donde descargaste el archivo.

### 1. Ver qué departamentos hay disponibles

```
e14 list
```

Muestra todos los departamentos con el número de puestos y una estimación de cuántas actas hay.

```
e14 list --dept cauca
```

Muestra los municipios de ese departamento con sus conteos.

---

### 2. Descargar las actas

**Ver cuánto hay sin descargar (sin descargar nada):**
```
e14 download --dept cauca --municipio popayan --dry-run
```

**Descargar:**
```
e14 download --dept cauca --municipio popayan
```

El programa pide confirmación antes de empezar. Las actas quedan en una carpeta `output/` dentro del directorio actual.

También puedes descargar un departamento completo:
```
e14 download --dept cauca
```

---

### 3. Si la descarga se interrumpe

Si se corta la conexión o cierras el programa, no pasa nada — lo que ya se descargó queda guardado. El programa te muestra exactamente cómo retomar:

```
  ✗ Interrumpido en el lote 4

  Para retomar ejecuta:
    e14 download --dept cauca --municipio popayan --lote-inicio 4
```

Copia ese comando y ejecútalo cuando quieras continuar.

---

### 4. Revisar las actas con el visor

```
e14 viewer --dir output/cauca_popayan
```

Esto abre automáticamente el visor en tu navegador (`http://localhost:8080`).

**Atajos del visor:**

| Tecla | Acción |
|---|---|
| `←` `→` | Acta anterior / siguiente |
| `O` | Marcar como OK |
| `S` | Marcar como sospechosa |
| `C` | Copiar mensaje de reporte |

Cuando marcas un acta como sospechosa y presionas **C**, el visor copia al portapapeles un mensaje como este, listo para pegar en WhatsApp:

```
⚠️ Acta posiblemente corrupta
Departamento: Cauca
Municipio:    Popayán
Puesto:       Institución Educativa La Paz (z01-p03)
Mesa:         002
Archivo:      E14_z01_p03_m002.pdf
```

**El visor recuerda dónde ibas.** Cada acta que revisas queda marcada automáticamente como vista. Si cierras el navegador o la computadora y vuelves a abrir el visor, arranca en la primera acta que no has visto todavía — sin tener que buscar dónde quedaste.

Si quieres empezar desde el principio:
```
e14 viewer --dir output/cauca_popayan --desde-inicio
```

---

## Ejemplo completo paso a paso

```
# 1. Ver municipios de Cauca
e14 list --dept cauca

# 2. Ver cuántas actas hay en Popayán antes de descargar
e14 download --dept cauca --municipio popayan --dry-run

# 3. Descargar (confirmar con "s")
e14 download --dept cauca --municipio popayan

# 4. Abrir el visor para revisar
e14 viewer --dir output/cauca_popayan
```

---

## Preguntas frecuentes

**¿Cuánto espacio ocupa?**
Depende del municipio. Cada acta pesa entre 200 KB y 1 MB. El visor te muestra el estimado antes de descargar.

**¿Puedo descargar varios municipios?**
Sí, ejecuta el comando `download` una vez por municipio. El visor acepta cualquier carpeta de descarga.

**¿Qué pasa si ejecuto el comando dos veces?**
Las actas que ya están descargadas se omiten automáticamente. Solo descarga lo que falta.

**¿Necesito internet para usar el visor?**
No. Una vez descargadas las actas, el visor funciona completamente sin conexión.
