import 'package:material_ui/material_ui.dart';

import '../api.dart';
import '../models.dart';
import '../texts.dart';
import '../ui.dart';

/// Parts put into the product, where the old ones went, and taking more from stock.
class OrderParts extends StatefulWidget {
  const OrderParts({super.key, required this.detail, required this.reload});
  final OrderDetail detail;
  final Future<void> Function() reload;

  @override
  State<OrderParts> createState() => _OrderPartsState();
}

class _OrderPartsState extends State<OrderParts> with Task {
  final _q = TextEditingController();
  final _amounts = <String, TextEditingController>{};
  final _why = <int, TextEditingController>{};
  final _fate = <int, String>{};
  List<Part>? _found;

  Order get _order => widget.detail.order;

  @override
  void dispose() {
    for (final c in [_q, ..._amounts.values, ..._why.values]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _fetch() async {
    final out = await Api.instance.get('/orders/${_order.id}/available?${Uri(queryParameters: {'q': _q.text}).query}');
    _found = (out as List).cast<Json>().map(Part.new).toList();
  }

  Future<bool> _change(String path, Json body) => run(() async {
    await Api.instance.post('/orders/${_order.id}$path', {'version': _order.version, ...body});
    await widget.reload();
  }, onStale: widget.reload);

  Future<void> _move(Part p, int quantity) async {
    final ok = await _change('/parts', {'part_id': p.partId, 'org_id': p.orgId, 'condition': p.condition, 'quantity': quantity});
    if (ok && _found != null && mounted) await run(_fetch);
  }

  Future<void> _take(Part p) async {
    final c = _amounts[p.key]!;
    final n = c.text.trim().isEmpty ? 1 : int.tryParse(c.text.trim());
    if (n == null || n < 1) {
      setState(() => error = errorText(ApiError(422, 'invalid', 'quantity')));
      return;
    }
    await _move(p, n);
    if (mounted && error.isEmpty) c.clear();
  }

  String _name(String code, String name, String nameEn) => '$code ${pick(name, nameEn)}';

  Widget _row(List<Widget> texts, {Widget? action}) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 2),
    child: Row(
      spacing: 8,
      children: [
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, spacing: 2, children: texts),
        ),
        ?action,
      ],
    ),
  );

  @override
  Widget build(BuildContext context) {
    final d = widget.detail;
    final edit = d.may('parts');
    final missing = edit ? unregistered(d.parts, d.oldParts) : <(Part, int)>[];
    const bold = TextStyle(fontWeight: FontWeight.w600);
    return Section(
      title: t('order.parts'),
      children: [
        if (d.parts.isEmpty) Hint(t('none')),
        for (final p in d.parts)
          _row([
            Text('${_name(p.code, p.name, p.nameEn)} × ${p.quantity} ${p.unit}'),
            Hint([if (p.condition == 'refurb') t('condition.refurb'), p.orgName].join(' · ')),
          ], action: edit ? OutlinedButton(onPressed: busy ? null : () => _move(p, -1), child: Text('${t('order.putBack')} 1')) : null),
        if (error.isNotEmpty) Notice(error, bad: true),
        if (d.oldParts.isNotEmpty || missing.isNotEmpty) ...[const Divider(), Text(t('old.title'), style: bold), if (edit) Hint(t('old.hint'))],
        for (final o in d.oldParts)
          _row(
            [
              Text('${_name(o.code, o.name, o.nameEn)} × ${o.quantity}'),
              Tag(t('oldStatus.${o.status}')),
              Hint([o.number, if (o.note.isNotEmpty) o.note].join(' · ')),
            ],
            action: edit && const {'judge', 'customer', 'absent'}.contains(o.status)
                ? OutlinedButton(onPressed: busy ? null : () => _change('/old-parts/${o.id}/void', {}), child: Text(t('old.undo')))
                : null,
          ),
        for (final (p, n) in missing) ..._register(p, n),
        if (edit) ...[
          const Divider(),
          TextField(
            controller: _q,
            textInputAction: TextInputAction.search,
            onSubmitted: (_) => run(_fetch),
            decoration: InputDecoration(
              labelText: t('stock.search'),
              suffixIcon: IconButton(icon: const Icon(Icons.search), tooltip: t('search'), onPressed: busy ? null : () => run(_fetch)),
            ),
          ),
          if (_found?.isEmpty ?? false) Hint(t('order.noStock')),
          for (final p in _found ?? <Part>[])
            _row(
              [
                Text(_name(p.code, p.name, p.nameEn)),
                if (p.condition == 'refurb') Tag(t('condition.refurb')),
                if (!p.fits) Tag(t('order.fitsNot'), tone: 'wait'),
                Hint(t('order.inStock', {'org': p.orgName, 'n': p.quantity, 'unit': p.unit})),
              ],
              action: Row(
                spacing: 8,
                children: [
                  SizedBox(
                    width: 72,
                    child: TextField(
                      controller: _amounts[p.key] ??= TextEditingController(),
                      keyboardType: TextInputType.number,
                      decoration: InputDecoration(labelText: t('field.quantity'), hintText: '1'),
                    ),
                  ),
                  OutlinedButton(onPressed: busy ? null : () => _take(p), child: Text(t('order.addPart'))),
                ],
              ),
            ),
        ],
      ],
    );
  }

  List<Widget> _register(Part p, int n) {
    final fate = _fate[p.partId] ?? 'judge';
    final why = _why[p.partId] ??= TextEditingController();
    return [
      _row([
        Text(_name(p.code, p.name, p.nameEn)),
        Tag(t('old.missing', {'n': n}), tone: 'wait'),
      ]),
      DropdownButtonFormField<String>(
        initialValue: fate,
        isExpanded: true,
        decoration: InputDecoration(labelText: t('old.title')),
        items: [
          for (final s in ['judge', 'customer', 'absent']) DropdownMenuItem(value: s, child: Text(t('old.to_$s'))),
        ],
        onChanged: (v) => setState(() => _fate[p.partId] = v!),
      ),
      if (fate == 'absent')
        TextField(
          controller: why,
          decoration: InputDecoration(labelText: t('old.absentWhy')),
        ),
      OutlinedButton(
        onPressed: busy
            ? null
            : () async {
                final ok = await _change('/old-parts', {'part_id': p.partId, 'quantity': n, 'status': fate, 'note': fate == 'absent' ? why.text : ''});
                if (ok) why.clear();
              },
        child: Text(t('old.register')),
      ),
    ];
  }
}
