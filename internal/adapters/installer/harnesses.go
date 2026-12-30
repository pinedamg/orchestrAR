package installer

import (
	"fmt"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// HarnessField describes a single editable parameter for a built-in harness.
type HarnessField struct {
	Key     string
	Label   string
	Help    string
	Kind    string // bool | enum | int | float | string | list
	Options []string
	Get     func(*domain.Config) string
	Set     func(*domain.Config, string) error
}

// HarnessSpec describes one of the 8 built-in orchestrAR harnesses and its settings.
type HarnessSpec struct {
	ID          string
	Name        string
	Tier        string // P0 | P1 | P2
	Description string
	IsEnabled   func(domain.Config) bool
	SetEnabled  func(*domain.Config, bool)
	Summary     func(domain.Config) string
	Fields      []HarnessField
}

// BuiltinHarnessSpecs returns metadata and editable settings for all 8 built-in harnesses.
func BuiltinHarnessSpecs() []HarnessSpec {
	return []HarnessSpec{
		lineBudgetSpec(),
		shellSafetySpec(),
		antiCheatSpec(),
		tddSpec(),
		stopGateSpec(),
		archLayersSpec(),
		specGateSpec(),
		breakerSpec(),
	}
}

// IsHarnessEnabled returns whether the named built-in harness is enabled in cfg.
func IsHarnessEnabled(cfg domain.Config, id string) bool {
	for _, s := range BuiltinHarnessSpecs() {
		if s.ID == id {
			return s.IsEnabled(cfg)
		}
	}
	return false
}

func lineBudgetSpec() HarnessSpec {
	return HarnessSpec{
		ID: "line_budget", Name: "Line Budget", Tier: "P2",
		Description: "Evita archivos gigantes: limita líneas por archivo nuevo y cuánto puede crecer un archivo viejo.",
		IsEnabled:   func(c domain.Config) bool { return c.Limits.MaxFileLines > 0 || c.Limits.MaxTSXLines > 0 },
		SetEnabled: func(c *domain.Config, on bool) {
			if on {
				if c.Limits.MaxFileLines <= 0 {
					c.Limits.MaxFileLines = 300
				}
				if c.Limits.MaxTSXLines <= 0 {
					c.Limits.MaxTSXLines = 450
				}
			} else {
				c.Limits.MaxFileLines = 0
				c.Limits.MaxTSXLines = 0
			}
		},
		Summary: func(c domain.Config) string {
			if c.Limits.MaxFileLines <= 0 && c.Limits.MaxTSXLines <= 0 {
				return "desactivado"
			}
			return fmt.Sprintf("máx %d líneas (UI %d, legacy +%d)", c.Limits.MaxFileLines, c.Limits.MaxTSXLines, c.Limits.LegacyMaxDeltaLines)
		},
		Fields: []HarnessField{
			boolField("enabled", "Activado", "Activa o apaga el límite de tamaño de archivos (0 = apagado).", func(c *domain.Config) bool { return lineBudgetSpec().IsEnabled(*c) }, func(c *domain.Config, v bool) { lineBudgetSpec().SetEnabled(c, v) }),
			intField("max_file_lines", "Máx líneas archivo", "Límite para archivos de código nuevo (.go, .py, .ts, .rb, etc.).", 0, 5000, func(c *domain.Config) *int { return &c.Limits.MaxFileLines }),
			intField("max_tsx_lines", "Máx líneas UI/TSX", "Límite más holgado para componentes UI (.tsx, .jsx, .vue, .svelte).", 0, 5000, func(c *domain.Config) *int { return &c.Limits.MaxTSXLines }),
			intField("legacy_max_delta_lines", "Crecimiento legacy (+)", "Líneas extra permitidas en archivos viejos que ya pasaban el límite.", 0, 500, func(c *domain.Config) *int { return &c.Limits.LegacyMaxDeltaLines }),
			listField("ignore_paths", "Rutas ignoradas", "Patrones glob separados por coma que no se controlan (ej. vendor, dist).", func(c *domain.Config) *[]string { return &c.Limits.IgnorePaths }),
		},
	}
}

func shellSafetySpec() HarnessSpec {
	return HarnessSpec{
		ID: "shell_safety", Name: "Shell Safety (AST)", Tier: "P0",
		Description: "Analiza comandos con AST para bloquear operaciones destructivas (obligatorio P0, siempre activo).",
		IsEnabled:   func(domain.Config) bool { return true },
		SetEnabled:  func(*domain.Config, bool) {},
		Summary: func(c domain.Config) string {
			return fmt.Sprintf("obligatorio · %d bloqueos · %d con pregunta", len(c.Safety.DenyPatterns), len(c.Safety.ForceAskPatterns))
		},
		Fields: []HarnessField{
			boolField("block_no_verify", "Bloquear --no-verify", "Impide que el agente saltee git hooks (commits/pushes sin chequear).", func(c *domain.Config) bool { return c.Safety.BlockNoVerify }, func(c *domain.Config, v bool) { c.Safety.BlockNoVerify = v }),
			boolField("block_foreground_dev_servers", "Bloquear servers bloqueantes", "Evita comandos que cuelgan la terminal (npm run dev, rails s en foreground).", func(c *domain.Config) bool { return c.Safety.BlockForegroundDevServers }, func(c *domain.Config, v bool) { c.Safety.BlockForegroundDevServers = v }),
			boolField("require_sudo_askpass", "Exigir sudo -A", "Obliga a usar diálogo gráfico (-A) para que sudo no quede colgado.", func(c *domain.Config) bool { return c.Safety.RequireSudoAskpass }, func(c *domain.Config, v bool) { c.Safety.RequireSudoAskpass = v }),
			regexListField("deny_patterns", "Patrones prohibidos", "Regex separadas por coma que siempre se bloquean (deny).", func(c *domain.Config) *[]string { return &c.Safety.DenyPatterns }),
			regexListField("force_ask_patterns", "Patrones con pregunta", "Regex separadas por coma que piden tu aprobación (force_ask/ask).", func(c *domain.Config) *[]string { return &c.Safety.ForceAskPatterns }),
		},
	}
}

func antiCheatSpec() HarnessSpec {
	return HarnessSpec{
		ID: "anti_cheat_guard", Name: "Anti-Cheat Guard", Tier: "P0",
		Description: "Impide que el agente desactive reglas, borre asserts o modifique tests para pasar fácil.",
		IsEnabled:   func(c domain.Config) bool { return c.AntiCheat.Enabled },
		SetEnabled:  func(c *domain.Config, on bool) { c.AntiCheat.Enabled = on },
		Summary: func(c domain.Config) string {
			if !c.AntiCheat.Enabled {
				return "desactivado"
			}
			return fmt.Sprintf("protege %d rutas · lease %d min", len(c.AntiCheat.ProtectedPaths), c.AntiCheat.DefaultLeaseMinutes)
		},
		Fields: []HarnessField{
			boolField("enabled", "Activado", "Protege configuraciones críticas e integridad de los tests.", func(c *domain.Config) bool { return c.AntiCheat.Enabled }, func(c *domain.Config, v bool) { c.AntiCheat.Enabled = v }),
			boolField("protect_tests", "Proteger tests", "Bloquea ediciones a archivos de test mientras no estés en modo unlock.", func(c *domain.Config) bool { return c.AntiCheat.ProtectTests }, func(c *domain.Config, v bool) { c.AntiCheat.ProtectTests = v }),
			boolField("block_suppressions", "Bloquear supresiones", "Rechaza comentarios tipo noqa, ts-ignore o nolint nuevos.", func(c *domain.Config) bool { return c.AntiCheat.BlockSuppressions }, func(c *domain.Config, v bool) { c.AntiCheat.BlockSuppressions = v }),
			boolField("block_assertion_drop", "Bloquear borrado asserts", "Detecta cuando se eliminan aserciones en tests existentes.", func(c *domain.Config) bool { return c.AntiCheat.BlockAssertionDrop }, func(c *domain.Config, v bool) { c.AntiCheat.BlockAssertionDrop = v }),
			intField("default_lease_minutes", "Duración unlock (min)", "Minutos por defecto al ejecutar `orchestrar unlock` manualmente.", 1, 240, func(c *domain.Config) *int { return &c.AntiCheat.DefaultLeaseMinutes }),
			listField("protected_paths", "Rutas protegidas", "Archivos de gobernanza/CI que el agente no puede editar solo.", func(c *domain.Config) *[]string { return &c.AntiCheat.ProtectedPaths }),
		},
	}
}

func tddSpec() HarnessSpec {
	return HarnessSpec{
		ID: "tdd_red_lock", Name: "TDD RED-Lock", Tier: "P1",
		Description: "Exige correr un test que falle (RED) antes de permitir escribir código de producción.",
		IsEnabled:   func(c domain.Config) bool { return c.TDD.Mode == "red-lock" },
		SetEnabled: func(c *domain.Config, on bool) {
			if on {
				c.TDD.Mode = "red-lock"
			} else {
				c.TDD.Mode = "off"
			}
		},
		Summary: func(c domain.Config) string {
			if c.TDD.Mode != "red-lock" {
				return "desactivado"
			}
			return fmt.Sprintf("ventana %d min tras test rojo", c.TDD.RedWindowSeconds/60)
		},
		Fields: []HarnessField{
			enumField("mode", "Modo", "red-lock exige test fallando primero; off desactiva la regla.", []string{"off", "red-lock"}, func(c *domain.Config) *string { return &c.TDD.Mode }),
			intField("red_window_seconds", "Ventana RED (seg)", "Segundos que dura habilitada la edición tras un test fallando.", 30, 7200, func(c *domain.Config) *int { return &c.TDD.RedWindowSeconds }),
			boolField("require_real_failure", "Exigir fallo real", "No cuenta errores de sintaxis/infraestructura como RED válido.", func(c *domain.Config) bool { return c.TDD.RequireRealFailure }, func(c *domain.Config, v bool) { c.TDD.RequireRealFailure = v }),
			boolField("require_existing_tests", "Solo si ya hay tests", "No bloquea repos vacíos sin suite de tests configurada.", func(c *domain.Config) bool { return c.TDD.RequireExistingTests }, func(c *domain.Config, v bool) { c.TDD.RequireExistingTests = v }),
			listField("prod_paths", "Rutas de producción", "Carpetas que requieren TDD antes de editar (ej. cmd/, internal/, src/).", func(c *domain.Config) *[]string { return &c.TDD.ProdPaths }),
			strField("skip_env", "Variable bypass", "Variable de entorno para refactors puros sin cambio de comportamiento.", func(c *domain.Config) *string { return &c.TDD.SkipEnv }),
		},
	}
}

func stopGateSpec() HarnessSpec {
	return HarnessSpec{
		ID: "stop_gate", Name: "Stop Gate", Tier: "P1",
		Description: "Antes de cerrar el turno del agente, corre build/tests/check sobre lo tocado.",
		IsEnabled:   func(c domain.Config) bool { return c.Stop.Enabled },
		SetEnabled:  func(c *domain.Config, on bool) { c.Stop.Enabled = on },
		Summary: func(c domain.Config) string {
			if !c.Stop.Enabled {
				return "desactivado"
			}
			return fmt.Sprintf("hasta %d reintentos · check >%d archivos", c.Stop.MaxRetries, c.Stop.MediumThreshold)
		},
		Fields: []HarnessField{
			boolField("enabled", "Activado", "Verifica cambios antes de dejar terminar al agente.", func(c *domain.Config) bool { return c.Stop.Enabled }, func(c *domain.Config, v bool) { c.Stop.Enabled = v }),
			intField("max_retries", "Máx reintentos (0..10)", "Veces seguidas que le pide corregir antes de devolverte el control.", 0, 10, func(c *domain.Config) *int { return &c.Stop.MaxRetries }),
			intField("medium_threshold", "Umbral check medio", "Cantidad de archivos modificados que dispara verificación completa.", 1, 50, func(c *domain.Config) *int { return &c.Stop.MediumThreshold }),
		},
	}
}

func archLayersSpec() HarnessSpec {
	return HarnessSpec{
		ID: "arch_layers", Name: "Architecture Layers", Tier: "P1",
		Description: "Controla imports prohibidos entre capas (ej. domain no puede importar adapters).",
		IsEnabled: func(c domain.Config) bool {
			if c.Architecture.Preset == "" || c.Architecture.Preset == "off" {
				return false
			}
			return c.Architecture.Preset != "custom" || len(c.Architecture.Layers) > 0
		},
		SetEnabled: func(c *domain.Config, on bool) {
			if on && (c.Architecture.Preset == "" || c.Architecture.Preset == "off") {
				c.Architecture.Preset = "hexagonal"
			} else if !on {
				c.Architecture.Preset = "off"
			}
		},
		Summary: func(c domain.Config) string {
			if c.Architecture.Preset == "" || c.Architecture.Preset == "off" {
				return "desactivado"
			}
			if c.Architecture.Preset == "custom" && len(c.Architecture.Layers) == 0 {
				return "custom (sin capas definidas)"
			}
			return "arquitectura " + c.Architecture.Preset
		},
		Fields: []HarnessField{
			enumField("preset", "Preset arquitectura", "off, hexagonal, clean o custom (capas definidas en TOML).", []string{"off", "hexagonal", "clean", "custom"}, func(c *domain.Config) *string { return &c.Architecture.Preset }),
		},
	}
}

func specGateSpec() HarnessSpec {
	return HarnessSpec{
		ID: "bdd_spec_gate", Name: "BDD Spec Gate", Tier: "P1",
		Description: "Exige un doc de especificación con Use Cases y Acceptance Criteria antes de programar.",
		IsEnabled:   func(c domain.Config) bool { return c.SpecGate.Enabled },
		SetEnabled:  func(c *domain.Config, on bool) { c.SpecGate.Enabled = on },
		Summary: func(c domain.Config) string {
			if !c.SpecGate.Enabled {
				return "desactivado"
			}
			return fmt.Sprintf("exige %d secciones en %d rutas", len(c.SpecGate.RequiredSections), len(c.SpecGate.Paths))
		},
		Fields: []HarnessField{
			boolField("enabled", "Activado", "Exige spec previa antes de editar código de producción.", func(c *domain.Config) bool { return c.SpecGate.Enabled }, func(c *domain.Config, v bool) { c.SpecGate.Enabled = v }),
			listField("paths", "Carpetas de specs", "Dónde buscar documentos de especificación (ej. docs/specs/).", func(c *domain.Config) *[]string { return &c.SpecGate.Paths }),
			listField("required_sections", "Secciones obligatorias", "Encabezados requeridos dentro del spec (ej. Use Cases).", func(c *domain.Config) *[]string { return &c.SpecGate.RequiredSections }),
			listField("prod_paths", "Rutas de producción", "Carpetas protegidas por este gate.", func(c *domain.Config) *[]string { return &c.SpecGate.ProdPaths }),
			strField("skip_env", "Variable bypass", "Variable de entorno para omitir en emergencias.", func(c *domain.Config) *string { return &c.SpecGate.SkipEnv }),
		},
	}
}

func breakerSpec() HarnessSpec {
	return HarnessSpec{
		ID: "semantic_breaker", Name: "Semantic Breaker", Tier: "P2",
		Description: "Corta bucles cuando el agente repite ediciones casi iguales sin avanzar.",
		IsEnabled:   func(c domain.Config) bool { return c.Breaker.Enabled },
		SetEnabled:  func(c *domain.Config, on bool) { c.Breaker.Enabled = on },
		Summary: func(c domain.Config) string {
			if !c.Breaker.Enabled {
				return "desactivado"
			}
			return fmt.Sprintf("modo %s tras %d turnos similares", c.Breaker.Action, c.Breaker.MaxStagnantTurns)
		},
		Fields: []HarnessField{
			boolField("enabled", "Activado", "Detecta repetición sin progreso en una sesión.", func(c *domain.Config) bool { return c.Breaker.Enabled }, func(c *domain.Config, v bool) { c.Breaker.Enabled = v }),
			enumField("action", "Severidad", "deny bloquea el loop; warn solo avisa por stderr.", []string{"deny", "warn"}, func(c *domain.Config) *string { return &c.Breaker.Action }),
			floatField("similarity_threshold", "Similitud (0.1..1.0)", "Qué tan parecido debe ser el cambio para contarlo como repetido.", 0.1, 1.0, func(c *domain.Config) *float64 { return &c.Breaker.SimilarityThreshold }),
			intField("max_stagnant_turns", "Turnos estancados", "Cantidad de repeticiones seguidas antes de actuar.", 1, 20, func(c *domain.Config) *int { return &c.Breaker.MaxStagnantTurns }),
		},
	}
}
