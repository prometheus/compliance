// Copyright 2026 The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package promqle2e_test

import (
	"context"
	"testing"
	"time"

	"github.com/efficientgo/e2e"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/model"
	"github.com/prometheus/compliance/promqle2e"
)

type waitBackend struct {
	ingested bool
	queried  bool
	closed   bool
	samples  model.Matrix
}

func (b *waitBackend) Ref() string { return "wait" }
func (b *waitBackend) StartAndWaitReady(_ testing.TB, env e2e.Environment) promqle2e.RunningBackend {
	env.AddCloser(func() { b.closed = true })
	return b
}
func (b *waitBackend) API() v1.API                         { return waitAPI{backend: b} }
func (b *waitBackend) CollectionLabels() map[string]string { return nil }
func (b *waitBackend) IngestSamples(_ context.Context, _ testing.TB, scrapes [][]*dto.MetricFamily) {
	b.ingested = true
	for _, scrape := range scrapes {
		for _, family := range scrape {
			for _, metric := range family.GetMetric() {
				labels := model.Metric{model.MetricNameLabel: model.LabelValue(family.GetName())}
				for _, label := range metric.GetLabel() {
					labels[model.LabelName(label.GetName())] = model.LabelValue(label.GetValue())
				}
				b.samples = append(b.samples, &model.SampleStream{Metric: labels, Values: []model.SamplePair{{Timestamp: model.Time(metric.GetTimestampMs()), Value: model.SampleValue(metric.GetCounter().GetValue())}}})
			}
		}
	}
}

type waitAPI struct {
	v1.API
	backend *waitBackend
}

func (a waitAPI) Query(_ context.Context, _ string, _ time.Time, _ ...v1.Option) (model.Value, v1.Warnings, v1.Infos, error) {
	a.backend.queried = true
	return a.backend.samples, nil, nil, nil
}

func TestRunAndWait(t *testing.T) {
	b := &waitBackend{}
	t.Run("parent", func(t *testing.T) {
		pt := promqle2e.NewScrapeStyleTest(t)
		pt.RegisterBackends(b)
		pt.SetCurrentTime(time.Unix(1_700_000_000, 0))
		counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "wait_test_counter_total", Help: "Test counter."})
		pt.Registerer().MustRegister(counter)
		counter.Inc()
		pt.RecordScrape(time.Second).Expect(counter, 1, b)
		pt.RunAndWait(context.Background())
		if !b.ingested {
			t.Error("RunAndWait returned before ingestion completed")
		}
		if !b.queried {
			t.Error("RunAndWait returned before the metric check completed")
		}
		if b.closed {
			t.Error("backend closed before the parent test completed")
		}
	})
	if !b.closed {
		t.Error("backend was not closed with the parent test")
	}
}
