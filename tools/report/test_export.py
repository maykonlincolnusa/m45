import io

from tensorboard.backend.event_processing.event_accumulator import EventAccumulator

import export

CSV = """kind,stage,opened_at,acknowledged_at,closed_at
EXCURSION,,1000,1010,1100
EXCURSION,,1500,,
STAGE_SLOW,inventory.decision,1200,,1300
STAGE_SLOW,orders.picking,1200,,1210
KIND_FROM_THE_FUTURE,,1200,,
"""


def test_each_failure_goes_to_the_domain_it_belongs_to():
    found = export.read(io.StringIO(CSV))
    assert {k: len(v) for k, v in found.items() if v} == {"2 excursao": 2, "4 pedidos": 1, "5 qualidade": 1}


def test_a_failure_counts_as_open_only_while_it_lasts():
    items = export.read(io.StringIO(CSV))["2 excursao"]
    open_at = dict(export.curves(items, 1000, 1600)["1 em aberto"])
    assert [open_at[t] for t in (1000, 1095, 1100, 1300, 1500, 1600)] == [1, 1, 0, 0, 1, 1]


def test_tensorboard_reads_what_was_written_with_the_real_times(tmp_path):
    found = export.read(io.StringIO(CSV))
    assert export.write(found, str(tmp_path), 1600.0) > 0
    acc = EventAccumulator(str(tmp_path / "2 excursao"))
    acc.Reload()
    ended = acc.Scalars("4 segundos ate encerrar")
    assert [(e.wall_time, e.value) for e in ended] == [(1100.0, 100.0)]
    summary = EventAccumulator(str(tmp_path / "0 resumo"))
    summary.Reload()
    body = summary.Tensors("resumo")[0].tensor_proto.string_val[0].decode()
    assert "| excursao | 2 | 1 | 100 s |" in body and "| auditoria | 0 | 0 | — |" in body


def test_nothing_to_report_is_not_an_error(tmp_path):
    empty = export.read(io.StringIO("kind,stage,opened_at,acknowledged_at,closed_at\n"))
    assert export.write(empty, str(tmp_path), 1600.0) > 0
