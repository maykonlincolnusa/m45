"""Early warning of an excursion in a cold room (docs/decisoes/0021-modelo-de-alerta-antecipado.md).

A small Keras network reads the last 60 s of the two sensors of a cold room and tells what is going on:
normal, door open, cooling failure or miscalibrated sensor. Trained on synthetic data from the simulator's
physics (excursion_data.py); every number of the report is measured here, by this run.

    python train.py --out /out          # what scripts/train.sh runs

Writes to --out: tensorboard/ (curves, confusion matrix, report text), results/model.keras,
results/metrics.json, results/*.png and results/relatorio.md."""

from __future__ import annotations

import argparse
import io
import json
import os
import platform
import random
import shutil
import time
from datetime import datetime, timezone

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt  # noqa: E402
import numpy as np  # noqa: E402

os.environ.setdefault("TF_CPP_MIN_LOG_LEVEL", "2")
import keras  # noqa: E402
import tensorflow as tf  # noqa: E402
from keras import layers  # noqa: E402

import excursion_data as data  # noqa: E402

SEED = 20261223
ALARM_P = 0.9          # an alarm needs this probability...
ALARM_RUN = 2          # ...in this many consecutive readings (4 s)


def build_model() -> keras.Model:
    inputs = keras.Input((data.WINDOW, data.FEATURES), name="ultimos_60s")
    x = layers.Conv1D(32, 3, padding="causal", activation="relu")(inputs)
    x = layers.Conv1D(32, 3, padding="causal", dilation_rate=2, activation="relu")(x)
    x = layers.GRU(32)(x)
    x = layers.Dropout(0.1)(x)
    x = layers.Dense(32, activation="relu")(x)
    outputs = layers.Dense(len(data.CLASSES), activation="softmax", name="situacao")(x)
    model = keras.Model(inputs, outputs, name="alerta_de_excursao")
    model.compile(optimizer=keras.optimizers.Adam(1e-3), loss="sparse_categorical_crossentropy", metrics=["accuracy"])
    return model


def first_alarm(probs: np.ndarray, cls: int, start: int) -> int | None:
    """First reading index (in sequence coordinates) where the class holds ALARM_P for ALARM_RUN readings."""
    run = 0
    for k, p in enumerate(probs[:, cls]):
        idx = k + data.WINDOW - 1
        run = run + 1 if p >= ALARM_P else 0
        if run >= ALARM_RUN and idx >= start:
            return idx
    return None


def sequence_probs(model: keras.Model, s: data.Sequence) -> np.ndarray:
    x, _ = data.windows([s], stride=1)
    return model.predict(x, verbose=0, batch_size=512)


def image_summary(fig) -> tf.Tensor:
    buf = io.BytesIO()
    fig.savefig(buf, format="png", dpi=110, bbox_inches="tight")
    buf.seek(0)
    return tf.expand_dims(tf.image.decode_png(buf.getvalue(), channels=4), 0)


def confusion(y_true: np.ndarray, y_pred: np.ndarray) -> np.ndarray:
    m = np.zeros((len(data.CLASSES),) * 2, dtype=np.int64)
    for t, p in zip(y_true, y_pred):
        m[t, p] += 1
    return m


def plot_confusion(m: np.ndarray):
    names = [data.LABELS_PT[c] for c in data.CLASSES]
    share = m / np.maximum(m.sum(axis=1, keepdims=True), 1)
    fig, ax = plt.subplots(figsize=(6.4, 5.2))
    ax.imshow(share, cmap="Blues", vmin=0, vmax=1)
    ax.set_xticks(range(len(names)), names, rotation=25, ha="right")
    ax.set_yticks(range(len(names)), names)
    ax.set_xlabel("Previsto pelo modelo")
    ax.set_ylabel("Situação real")
    for i in range(len(names)):
        for j in range(len(names)):
            ax.text(j, i, f"{share[i, j]:.1%}\n({m[i, j]})", ha="center", va="center", fontsize=8,
                    color="white" if share[i, j] > 0.5 else "#1b2733")
    ax.set_title("Matriz de confusão (janelas do conjunto de teste)")
    fig.tight_layout()
    return fig


def plot_history(h: dict):
    fig, axes = plt.subplots(1, 2, figsize=(10, 3.6))
    for ax, key, title in ((axes[0], "loss", "Perda"), (axes[1], "accuracy", "Acurácia")):
        ax.plot(range(1, len(h[key]) + 1), h[key], label="treino")
        ax.plot(range(1, len(h[f"val_{key}"]) + 1), h[f"val_{key}"], label="validação")
        ax.set_xlabel("Época")
        ax.set_title(title)
        ax.grid(alpha=0.3)
        ax.legend()
    fig.tight_layout()
    return fig


def plot_demo(s: data.Sequence, probs: np.ndarray, alarm: int | None):
    t = np.arange(len(s.readings)) * data.READ_EVERY_S
    fig, (a1, a2) = plt.subplots(2, 1, figsize=(9, 5.2), sharex=True)
    a1.plot(t, s.readings[:, 0], label="sensor 1")
    a1.plot(t, s.readings[:, 1], label="sensor 2")
    a1.axhspan(data.MIN_C, data.MAX_C, color="#3fb950", alpha=0.12, label="faixa 2 a 8 °C")
    if s.onset is not None:
        a1.axvline(s.onset * data.READ_EVERY_S, color="#93a1b2", ls="--", label="início da falha")
    if s.rule_opens is not None:
        a1.axvline(s.rule_opens * data.READ_EVERY_S, color="#ff6b61", label="regra abre a excursão")
    if alarm is not None:
        a1.axvline(alarm * data.READ_EVERY_S, color="#e3b341", lw=2, label="alerta do modelo")
    a1.set_ylabel("°C")
    a1.legend(fontsize=8, loc="upper left")
    a1.set_title("Cena da demonstração: falha de refrigeração na câmara (constantes do simulador)")
    tt = t[data.WINDOW - 1:]
    for c in range(len(data.CLASSES)):
        a2.plot(tt, probs[:, c], label=data.LABELS_PT[data.CLASSES[c]])
    a2.axhline(ALARM_P, color="#93a1b2", ls=":", lw=1)
    a2.set_ylabel("probabilidade")
    a2.set_xlabel("segundos")
    a2.legend(fontsize=8, loc="center left")
    fig.tight_layout()
    return fig


def stats(values: list[float]) -> dict:
    if not values:
        return {"n": 0}
    a = np.array(values, dtype=float)
    return {"n": int(a.size), "mediana": float(np.median(a)), "p90": float(np.percentile(a, 90)),
            "min": float(a.min()), "max": float(a.max())}


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--per-class", type=int, default=500, help="sequences per class for training")
    ap.add_argument("--epochs", type=int, default=25)
    args = ap.parse_args()

    random.seed(SEED)
    np.random.seed(SEED)
    keras.utils.set_random_seed(SEED)
    tf.config.experimental.enable_op_determinism()

    results = os.path.join(args.out, "results")
    logdir = os.path.join(args.out, "tensorboard")
    shutil.rmtree(logdir, ignore_errors=True)
    os.makedirs(results, exist_ok=True)

    t0 = time.perf_counter()
    train_seqs = data.generate(SEED, args.per_class)
    val_seqs = data.generate(SEED + 1, max(args.per_class // 4, 20))
    test_seqs = data.generate(SEED + 2, max(args.per_class // 4, 20))
    x_train, y_train = data.windows(train_seqs, stride=3)
    x_val, y_val = data.windows(val_seqs, stride=3)
    x_test, y_test = data.windows(test_seqs, stride=1)
    gen_s = time.perf_counter() - t0
    print(f"dados: {len(train_seqs)} sequências de treino, {len(x_train)} janelas; validação {len(x_val)}; teste {len(x_test)} "
          f"({gen_s:.1f} s)", flush=True)

    counts = np.bincount(y_train, minlength=len(data.CLASSES))
    class_weight = {i: float(len(y_train) / (len(data.CLASSES) * max(c, 1))) for i, c in enumerate(counts)}

    model = build_model()
    callbacks = [
        keras.callbacks.TensorBoard(log_dir=logdir, histogram_freq=0, write_graph=False, update_freq="epoch", profile_batch=0),
        keras.callbacks.EarlyStopping(monitor="val_loss", patience=4, restore_best_weights=True),
    ]
    t1 = time.perf_counter()
    hist = model.fit(x_train, y_train, validation_data=(x_val, y_val), epochs=args.epochs, batch_size=256,
                     class_weight=class_weight, callbacks=callbacks, verbose=2)
    train_s = time.perf_counter() - t1

    t2 = time.perf_counter()
    y_pred = model.predict(x_test, verbose=0, batch_size=1024).argmax(axis=1)
    infer_ms = (time.perf_counter() - t2) / len(x_test) * 1000
    m = confusion(y_test, y_pred)
    per_class = {}
    for i, c in enumerate(data.CLASSES):
        tp, fp, fn = m[i, i], m[:, i].sum() - m[i, i], m[i, :].sum() - m[i, i]
        precision = float(tp / max(tp + fp, 1))
        recall = float(tp / max(tp + fn, 1))
        per_class[c] = {"precisao": precision, "sensibilidade": recall,
                        "f1": float(2 * precision * recall / max(precision + recall, 1e-9)), "janelas": int(m[i, :].sum())}
    accuracy = float((y_pred == y_test).mean())

    # Sequence level: how early the cooling failure is recognized, and false alarms.
    cooling, drift, lead = [], [], []
    false_cooling = {"NORMAL": 0, "DOOR_OPEN": 0, "SENSOR_DRIFT": 0}
    totals = {k: 0 for k in data.CLASSES}
    before_rule = 0
    for s in test_seqs:
        totals[s.scenario] += 1
        probs = sequence_probs(model, s)
        alarm = first_alarm(probs, data.CLASSES.index("COOLING_FAILURE"), 0)
        if s.scenario == "COOLING_FAILURE":
            a = first_alarm(probs, data.CLASSES.index("COOLING_FAILURE"), s.onset)
            if a is not None:
                cooling.append((a - s.onset) * data.READ_EVERY_S)
                if s.rule_opens is not None:
                    lead.append((s.rule_opens - a) * data.READ_EVERY_S)
                    before_rule += int(a < s.rule_opens)
        else:
            false_cooling[s.scenario] += int(alarm is not None)
        if s.scenario == "SENSOR_DRIFT":
            a = first_alarm(probs, data.CLASSES.index("SENSOR_DRIFT"), s.onset)
            if a is not None:
                drift.append((a - s.onset) * data.READ_EVERY_S)

    demo = {}
    demo_rng = random.Random(SEED + 3)
    for scenario in data.CLASSES:
        s = data.simulate(demo_rng, scenario, demo=True)
        probs = sequence_probs(model, s)
        alarm = first_alarm(probs, data.CLASSES.index("COOLING_FAILURE"), 0)
        demo[scenario] = {"alerta_de_falha_s": None if alarm is None else alarm * data.READ_EVERY_S,
                          "inicio_s": None if s.onset is None else s.onset * data.READ_EVERY_S,
                          "regra_abre_s": None if s.rule_opens is None else s.rule_opens * data.READ_EVERY_S}
        if scenario == "COOLING_FAILURE":
            fig = plot_demo(s, probs, alarm)
            fig.savefig(os.path.join(results, "cena-da-demonstracao.png"), dpi=110, bbox_inches="tight")
            demo_fig = fig

    total_s = time.perf_counter() - t0
    metrics = {
        "gerado_em": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "maquina": {"python": platform.python_version(), "arquitetura": platform.machine(), "sistema": platform.system(),
                    "cpus": os.cpu_count(), "tensorflow": tf.__version__, "keras": keras.__version__},
        "dados": {"semente": SEED, "sequencias": {"treino": len(train_seqs), "validacao": len(val_seqs), "teste": len(test_seqs)},
                  "janelas": {"treino": int(len(x_train)), "validacao": int(len(x_val)), "teste": int(len(x_test))}},
        "modelo": {"parametros": int(model.count_params()), "epocas": len(hist.history["loss"])},
        "tempo_s": {"geracao_dos_dados": round(gen_s, 1), "treino": round(train_s, 1), "total": round(total_s, 1)},
        "inferencia_ms_por_janela": round(infer_ms, 4),
        "teste": {"acuracia": accuracy, "por_classe": per_class, "matriz": m.tolist()},
        "alerta": {"regra": f"probabilidade >= {ALARM_P} em {ALARM_RUN} leituras seguidas",
                   "falha_detectada_em_s": stats(cooling), "antecedencia_sobre_a_regra_s": stats(lead),
                   "falhas_detectadas": f"{len(cooling)}/{totals['COOLING_FAILURE']}",
                   "antes_da_regra": f"{before_rule}/{sum(1 for s in test_seqs if s.scenario == 'COOLING_FAILURE' and s.rule_opens is not None)}",
                   "alarme_falso_de_falha": {k: f"{v}/{totals[k]}" for k, v in false_cooling.items()},
                   "sensor_descalibrado_detectado_em_s": stats(drift)},
        "cena_da_demonstracao": demo,
    }
    with open(os.path.join(results, "metrics.json"), "w", encoding="utf-8") as f:
        json.dump(metrics, f, ensure_ascii=False, indent=2)
    model.save(os.path.join(results, "model.keras"))

    cm_fig = plot_confusion(m)
    cm_fig.savefig(os.path.join(results, "matriz-de-confusao.png"), dpi=110, bbox_inches="tight")
    h_fig = plot_history(hist.history)
    h_fig.savefig(os.path.join(results, "curvas-de-treino.png"), dpi=110, bbox_inches="tight")

    report = render_report(metrics)
    with open(os.path.join(results, "relatorio.md"), "w", encoding="utf-8") as f:
        f.write(report)
    writer = tf.summary.create_file_writer(os.path.join(logdir, "relatorio"))
    with writer.as_default():
        tf.summary.image("matriz_de_confusao", image_summary(cm_fig), step=0)
        tf.summary.image("cena_da_demonstracao", image_summary(demo_fig), step=0)
        tf.summary.text("relatorio", report, step=0)
        tf.summary.scalar("teste/acuracia", accuracy, step=0)
    writer.flush()
    print(json.dumps({k: metrics[k] for k in ("tempo_s", "teste", "alerta")}, ensure_ascii=False, indent=1)[:3000])


def render_report(m: dict) -> str:
    t, a, d = m["teste"], m["alerta"], m["cena_da_demonstracao"]
    lines = [
        "# Relatório do modelo de alerta antecipado",
        "",
        f"Gerado por `ml/train.py` em {m['gerado_em']}. Todos os números abaixo foram medidos nesta execução.",
        "",
        "**Dados sintéticos:** gerados pela física do simulador (`services/simulator/sim.py`), com variação das constantes. "
        "O modelo não foi validado com câmara real.",
        "",
        "## Máquina e tempo",
        "",
        f"- Python {m['maquina']['python']}, TensorFlow {m['maquina']['tensorflow']}, Keras {m['maquina']['keras']}, "
        f"{m['maquina']['sistema']} {m['maquina']['arquitetura']}, {m['maquina']['cpus']} CPUs visíveis no contêiner.",
        f"- Geração dos dados: {m['tempo_s']['geracao_dos_dados']} s; treino: {m['tempo_s']['treino']} s "
        f"({m['modelo']['epocas']} épocas); total: {m['tempo_s']['total']} s.",
        f"- Modelo com {m['modelo']['parametros']:,} parâmetros; inferência em lote: {m['inferencia_ms_por_janela']} ms por janela.".replace(",", "."),
        "",
        "## Conjunto de teste",
        "",
        f"{m['dados']['sequencias']['teste']} sequências que o modelo nunca viu (semente diferente), "
        f"{m['dados']['janelas']['teste']:,} janelas de 60 s. Acurácia: **{t['acuracia']:.1%}**.".replace(",", "."),
        "",
        "| Situação | Precisão | Sensibilidade | F1 | Janelas |",
        "| --- | --- | --- | --- | --- |",
    ]
    for c, v in t["por_classe"].items():
        lines.append(f"| {data.LABELS_PT[c]} | {v['precisao']:.1%} | {v['sensibilidade']:.1%} | {v['f1']:.3f} | {v['janelas']} |")
    fd, ld = a["falha_detectada_em_s"], a["antecedencia_sobre_a_regra_s"]
    lines += [
        "",
        "## Alerta de falha de refrigeração",
        "",
        f"Alerta: {a['regra']}. A regra de referência é a da telemetria: qualquer sensor fora de 2 a 8 °C por 30 s seguidos.",
        "",
        f"- Falhas reconhecidas: {a['falhas_detectadas']}.",
    ]
    if fd.get("n"):
        lines.append(f"- Tempo do início da falha ao alerta: mediana {fd['mediana']:.0f} s, p90 {fd['p90']:.0f} s.")
    if ld.get("n"):
        lines.append(f"- Antecedência sobre a abertura da excursão pela regra: mediana {ld['mediana']:.0f} s, "
                     f"p90 {ld['p90']:.0f} s; alerta antes da regra em {a['antes_da_regra']} falhas.")
    lines += [
        f"- Alarme falso de falha: {a['alarme_falso_de_falha']['DOOR_OPEN']} sequências de porta aberta, "
        f"{a['alarme_falso_de_falha']['NORMAL']} normais e {a['alarme_falso_de_falha']['SENSOR_DRIFT']} com sensor descalibrado.",
    ]
    sd = a["sensor_descalibrado_detectado_em_s"]
    if sd.get("n"):
        lines.append(f"- Sensor descalibrado reconhecido em mediana {sd['mediana']:.0f} s depois do início.")
    c = d["COOLING_FAILURE"]
    lines += [
        "",
        "## Cena da demonstração",
        "",
        "Com exatamente as constantes do simulador (as da cena do painel):",
        "",
        f"- falha de refrigeração começa em {c['inicio_s']:.0f} s; alerta do modelo em "
        + (f"{c['alerta_de_falha_s']:.0f} s" if c["alerta_de_falha_s"] is not None else "nenhum momento")
        + "; a regra abre a excursão em "
        + (f"{c['regra_abre_s']:.0f} s" if c["regra_abre_s"] is not None else "nenhum momento") + ";",
        "- porta aberta por 10 s: "
        + ("sem alerta de falha" if d["DOOR_OPEN"]["alerta_de_falha_s"] is None else f"alerta de falha em {d['DOOR_OPEN']['alerta_de_falha_s']:.0f} s")
        + "; a regra " + ("não abre excursão" if d["DOOR_OPEN"]["regra_abre_s"] is None else "abre excursão") + ".",
        "",
        "![Cena da demonstração](cena-da-demonstracao.png)",
        "",
        "![Matriz de confusão](matriz-de-confusao.png)",
        "",
        "![Curvas de treino](curvas-de-treino.png)",
        "",
    ]
    return "\n".join(lines)


if __name__ == "__main__":
    main()
