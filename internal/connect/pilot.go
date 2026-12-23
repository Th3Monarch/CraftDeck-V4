// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package connect

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

var expectedPilotHeader = []string{"site", "direct_java", "direct_bedrock", "relay_java", "relay_bedrock"}

// Wilson95 computes the two-sided 95% Wilson score confidence interval (returned as percentages [low, high]).
func Wilson95(n, x int) []float64 {
	if n <= 0 {
		return nil
	}
	const z = 1.95996398454
	nf := float64(n)
	p := float64(x) / nf
	d := 1.0 + (z*z)/nf
	m := (p + (z*z)/(2.0*nf)) / d
	h := (z / d) * math.Sqrt((p*(1.0-p)+(z*z)/(4.0*nf))/nf)
	lo := round3(100.0 * math.Max(0.0, m-h))
	hi := round3(100.0 * math.Min(1.0, m+h))
	return []float64{lo, hi}
}

func round3(v float64) float64 {
	return math.Round(v*1000.0) / 1000.0
}

func makeMetric(success, eligible int) model.ConnectPilotMetric {
	if eligible <= 0 {
		return model.ConnectPilotMetric{}
	}
	return model.ConnectPilotMetric{
		Success:     success,
		Eligible:    eligible,
		Pct:         round3(100.0 * float64(success) / float64(eligible)),
		Wilson95Pct: Wilson95(eligible, success),
	}
}

// AnalyzePilotCSV computes Direct, Relay recovery, Java, Bedrock, Crossplay, Hybrid Global, and Wilson 95% CI stats.
func AnalyzePilotCSV(r io.Reader) (model.ConnectPilotReport, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return model.ConnectPilotReport{}, fmt.Errorf("CSV inválido: %w", err)
	}
	if len(rows) == 0 {
		return model.ConnectPilotReport{}, errors.New("el archivo piloto está vacío")
	}
	header := rows[0]
	if len(header) != len(expectedPilotHeader) {
		return model.ConnectPilotReport{}, errors.New("cabecera del piloto incorrecta")
	}
	for i, want := range expectedPilotHeader {
		got := strings.TrimPrefix(strings.TrimSpace(header[i]), "\ufeff")
		if got != want {
			return model.ConnectPilotReport{}, errors.New("cabecera del piloto incorrecta")
		}
	}

	seen := make(map[string]struct{})
	var (
		directBoth, directJava, directBedrock int
		relayAttempted, relayBoth             int
		relayJava, relayBedrock               int
		pending                               int
	)

	for idx, row := range rows[1:] {
		lineNo := idx + 2
		if len(row) != len(expectedPilotHeader) {
			return model.ConnectPilotReport{}, fmt.Errorf("fila mal formada en línea %d", lineNo)
		}
		site := strings.ToLower(strings.TrimSpace(row[0]))
		if site == "" {
			return model.ConnectPilotReport{}, fmt.Errorf("ID de hogar vacío en línea %d", lineNo)
		}
		if _, dup := seen[site]; dup {
			return model.ConnectPilotReport{}, fmt.Errorf("ID de hogar duplicado en línea %d", lineNo)
		}
		seen[site] = struct{}{}

		a := strings.TrimSpace(row[1])
		b := strings.TrimSpace(row[2])
		c := strings.TrimSpace(row[3])
		d := strings.TrimSpace(row[4])

		if (a != "0" && a != "1") || (b != "0" && b != "1") {
			return model.ConnectPilotReport{}, fmt.Errorf("faltan resultados de la vía directa en línea %d", lineNo)
		}
		if a == "1" {
			directJava++
		}
		if b == "1" {
			directBedrock++
		}

		if a == "1" && b == "1" {
			if c != "" || d != "" {
				return model.ConnectPilotReport{}, fmt.Errorf("deja vacío el respaldo al tener éxito directo en línea %d", lineNo)
			}
			directBoth++
		} else if c == "" && d == "" {
			pending++
		} else if (c == "0" || c == "1") && (d == "0" || d == "1") {
			relayAttempted++
			if c == "1" {
				relayJava++
			}
			if d == "1" {
				relayBedrock++
			}
			if c == "1" && d == "1" {
				relayBoth++
			}
		} else {
			return model.ConnectPilotReport{}, fmt.Errorf("se requieren ambas pruebas de respaldo en línea %d", lineNo)
		}
	}

	n := len(seen)
	if n == 0 {
		return model.ConnectPilotReport{}, errors.New("el archivo piloto está vacío")
	}
	report := model.ConnectPilotReport{
		EligibleSites:            n,
		DirectCrossplay:          makeMetric(directBoth, n),
		DirectJava:               makeMetric(directJava, n),
		DirectBedrock:            makeMetric(directBedrock, n),
		RelayRecovery:            makeMetric(relayBoth, relayAttempted),
		RelayJava:                makeMetric(relayJava, relayAttempted),
		RelayBedrock:             makeMetric(relayBedrock, relayAttempted),
		RescuedByRelay:           relayBoth,
		MissingRelayTests:        pending,
		ObservedMinimumHybridPct: round3(100.0 * float64(directBoth+relayBoth) / float64(n)),
	}
	if pending == 0 {
		hm := makeMetric(directBoth+relayBoth, n)
		report.HybridGlobal = &hm
	}
	return report, nil
}
