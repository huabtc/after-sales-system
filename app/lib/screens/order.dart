import 'package:flutter/foundation.dart';
import 'package:image_picker/image_picker.dart';
import 'package:material_ui/material_ui.dart';

import '../api.dart';
import '../models.dart';
import '../session.dart';
import '../texts.dart';
import '../ui.dart';
import 'parts.dart';
import 'sign_in.dart' show tryLaunch;

/// Steps made in the field. The others belong to the desk.
const _steps = {'quote', 'repair', 'qc'};

class OrderScreen extends StatefulWidget {
  const OrderScreen(this.id, {super.key});
  final int id;

  @override
  State<OrderScreen> createState() => _OrderScreenState();
}

class _OrderScreenState extends State<OrderScreen> with Task {
  OrderDetail? _d;
  int? _faultCode;
  final _machineCode = TextEditingController();
  final _minutes = TextEditingController();
  final _checks = TextEditingController();
  final _cause = TextEditingController();
  final _action = TextEditingController();
  final _quote = TextEditingController();
  final _photos = <int, Future<Uint8List>>{};

  List<TextEditingController> get _fields => [_machineCode, _minutes, _checks, _cause, _action];
  String get _path => '/orders/${widget.id}';

  @override
  void initState() {
    super.initState();
    for (final c in _fields) {
      c.addListener(() => setState(() {}));
    }
    run(_load);
  }

  @override
  void dispose() {
    for (final c in [..._fields, _quote]) {
      c.dispose();
    }
    super.dispose();
  }

  /// Text that is being typed stays, whatever else has changed.
  Future<void> _load({bool saved = false}) async {
    final keep = !saved && _dirty;
    final d = OrderDetail(await Api.instance.get(_path) as Json);
    if (!mounted) return;
    setState(() => _d = d);
    if (keep) return;
    final r = d.record;
    _faultCode = r?.faultCodeId;
    _machineCode.text = r?.machineCode ?? '';
    _minutes.text = r?.minutes?.toString() ?? '';
    _checks.text = r?.checks ?? '';
    _cause.text = r?.cause ?? '';
    _action.text = r?.action ?? '';
  }

  /// Whether the form holds something that has not been saved yet.
  bool get _dirty {
    final d = _d;
    if (d == null || !d.may('record')) return false;
    final r = d.record;
    return _faultCode != r?.faultCodeId ||
        _machineCode.text != (r?.machineCode ?? '') ||
        _minutes.text != (r?.minutes?.toString() ?? '') ||
        _checks.text != (r?.checks ?? '') ||
        _cause.text != (r?.cause ?? '') ||
        _action.text != (r?.action ?? '');
  }

  Future<void> _putRecord() async {
    final minutes = _minutes.text.trim();
    if (minutes.isNotEmpty && (int.tryParse(minutes) ?? 0) < 1) throw ApiError(422, 'invalid', 'minutes');
    await Api.instance.put('$_path/record', {
      'version': _d!.order.version,
      'fault_code_id': _faultCode,
      'machine_code': _machineCode.text,
      'minutes': int.tryParse(minutes),
      'checks': _checks.text,
      'cause': _cause.text,
      'action': _action.text,
    });
  }

  Future<void> _save() => run(() async {
    await _putRecord();
    await _load(saved: true);
  }, onStale: _load);

  Future<void> _act(String action) => run(() async {
    if (action == 'advance' && _dirty) {
      await _putRecord();
      await _load(saved: true);
    }
    await Api.instance.post('$_path/actions', {'action': action, 'version': _d!.order.version, 'note': '', 'tracking': ''});
    await _load(saved: true);
  }, onStale: _load);

  Future<void> _setQuote() => run(() async {
    final amount = toSmallest(_quote.text, currencyOf(_d!.order.number));
    if (amount == null || amount == 0) throw ApiError(422, 'invalid', 'amount');
    await Api.instance.put('$_path/quote', {'version': _d!.order.version, 'amount': amount});
    _quote.clear();
    await _load();
  }, onStale: _load);

  Future<void> _addPhotos(String stage) async {
    final source = await showModalBottomSheet<ImageSource>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(leading: const Icon(Icons.photo_camera), title: Text(t('mobile.takePhoto')), onTap: () => Navigator.pop(context, ImageSource.camera)),
            ListTile(leading: const Icon(Icons.photo_library), title: Text(t('mobile.pickPhoto')), onTap: () => Navigator.pop(context, ImageSource.gallery)),
          ],
        ),
      ),
    );
    if (source == null) return;
    await run(() async {
      // Asking for a quality makes iPhones hand over JPEG instead of HEIC.
      final picker = ImagePicker();
      final files = source == ImageSource.camera ? [?await picker.pickImage(source: source, imageQuality: 95)] : await picker.pickMultiImage(imageQuality: 95);
      try {
        for (final f in files) {
          await Api.instance.upload('$_path/photos', {'stage': stage}, await f.readAsBytes());
        }
      } finally {
        if (files.isNotEmpty) await _load();
      }
    });
  }

  Future<void> _launch(Uri uri) async {
    if (!await tryLaunch(uri) && mounted) setState(() => error = t('mobile.cannotOpen'));
  }

  Future<void> _confirmLeaving() async {
    final leave = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(t('mobile.leave')),
        content: Text(t('mobile.leaveHint')),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, true), child: Text(t('mobile.leaveYes'))),
          FilledButton(onPressed: () => Navigator.pop(context, false), child: Text(t('mobile.leaveNo'))),
        ],
      ),
    );
    if (leave == true && mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final d = _d;
    return PopScope(
      canPop: !_dirty,
      onPopInvokedWithResult: (done, _) {
        if (!done) _confirmLeaving();
      },
      child: Scaffold(
        appBar: AppBar(
          title: Text(d?.order.number ?? ''),
          bottom: busy ? const PreferredSize(preferredSize: Size.fromHeight(4), child: LinearProgressIndicator()) : null,
        ),
        bottomNavigationBar: error.isEmpty
            ? null
            : SafeArea(
                child: Padding(padding: const EdgeInsets.all(12), child: Notice(error, bad: true)),
              ),
        body: RefreshIndicator(
          onRefresh: () => run(_load),
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 720),
              // Not a ListView, which would forget what was typed in the parts section once it scrolls away.
              child: SingleChildScrollView(
                padding: const EdgeInsets.all(12),
                physics: const AlwaysScrollableScrollPhysics(),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (d == null && !busy) OutlinedButton(onPressed: () => run(_load), child: Text(t('mobile.retry'))),
                    if (d != null) ...[
                      _info(d),
                      if (d.order.customer case final c?) _customer(c),
                      // Before the repair the next step comes first; during it, after everything it needs.
                      if (d.order.status != 'repair') _next(d),
                      if (d.may('record') || d.record != null || d.photos.isNotEmpty) _record(d),
                      if (d.may('parts') || d.parts.isNotEmpty) OrderParts(detail: d, reload: _load),
                      if (d.order.status == 'repair') _next(d),
                      _history(d),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _info(OrderDetail d) {
    final o = d.order;
    final product = Session.instance.product(o.productId);
    return Section(
      title: t('order.info'),
      children: [
        Align(alignment: Alignment.centerLeft, child: Tag.status(o.status)),
        Fact(t('field.fault'), o.fault),
        Fact(t('field.product_id'), product == null ? '-' : pick(product.name, product.nameEn)),
        Fact(t(product?.hasSerial == false ? 'field.internal_id' : 'field.serial'), o.serial),
        Fact(t('field.mode'), t('mode.${o.mode}')),
        Fact(t('field.cover'), t('cover.${o.cover}')),
        Fact(t('field.warranty_until'), o.warrantyUntil),
        if (o.quoteAmount != null && o.quoteCurrency != null) Fact(t('order.quote'), money(o.quoteAmount!, o.quoteCurrency!)),
        if (o.outcome != null) Fact(t('field.outcome'), t('outcome.${o.outcome}')),
      ],
    );
  }

  Widget _customer(Customer c) => Section(
    title: t('field.customer'),
    children: [
      Fact(t('field.person'), c.name),
      Fact(t('field.phone'), c.phone),
      OutlinedButton.icon(
        icon: const Icon(Icons.phone),
        label: Text(t('mobile.call')),
        onPressed: () => _launch(Uri(scheme: 'tel', path: c.phone.replaceAll(RegExp(r'[^\d+]'), ''))),
      ),
      if (c.address.isNotEmpty) ...[
        Fact(t('field.address'), c.address),
        OutlinedButton.icon(
          icon: const Icon(Icons.map),
          label: Text(t('mobile.map')),
          // Google Maps does not open in China, and Apple's page opens on every phone.
          onPressed: () => _launch(Uri.https('maps.apple.com', '/', {'q': c.address})),
        ),
      ],
    ],
  );

  Widget _record(OrderDetail d) {
    final edit = d.may('record');
    final codes = Session.instance.faultCodes.where((f) => f.productId == d.order.productId && (f.active || f.id == _faultCode));
    String codeName(Named f) => '${f.code} ${pick(f.name, f.nameEn)}';
    Widget field(TextEditingController c, String key, {int lines = 1, TextInputType? keyboard}) => TextField(
      controller: c,
      minLines: lines,
      maxLines: lines == 1 ? 1 : 6,
      keyboardType: keyboard,
      decoration: InputDecoration(labelText: t('field.$key'), alignLabelWithHint: true),
    );
    return Section(
      title: t('order.record'),
      children: [
        if (edit) ...[
          Hint(t('order.recordHint')),
          DropdownButtonFormField<int>(
            // Built again when the value changes from outside.
            key: ValueKey(('fault', _faultCode)),
            initialValue: _faultCode,
            isExpanded: true,
            decoration: InputDecoration(labelText: t('field.fault_code_id')),
            items: [
              for (final f in codes)
                DropdownMenuItem(
                  value: f.id,
                  child: Text(codeName(f), overflow: TextOverflow.ellipsis),
                ),
            ],
            onChanged: (v) => setState(() => _faultCode = v),
          ),
          field(_machineCode, 'machine_code'),
          field(_checks, 'checks', lines: 2),
          field(_cause, 'cause', lines: 2),
          field(_action, 'action', lines: 2),
          field(_minutes, 'minutes', keyboard: TextInputType.number),
          OutlinedButton(onPressed: busy || !_dirty ? null : _save, child: Text(t(_dirty || d.record == null ? 'save' : 'saved'))),
        ] else if (d.record case final r?) ...[
          if (Session.instance.faultCode(r.faultCodeId) case final f?) Fact(t('field.fault_code_id'), codeName(f)),
          for (final (k, v) in [
            ('machine_code', r.machineCode),
            ('checks', r.checks),
            ('cause', r.cause),
            ('action', r.action),
            ('minutes', '${r.minutes ?? ''}'),
          ])
            if (v.isNotEmpty) Fact(t('field.$k'), v),
        ],
        Text(t('order.photos'), style: const TextStyle(fontWeight: FontWeight.w600)),
        if (edit)
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final s in ['before', 'opened', 'after'])
                OutlinedButton.icon(icon: const Icon(Icons.photo_camera), label: Text(t('stage.$s')), onPressed: busy ? null : () => _addPhotos(s)),
            ],
          ),
        if (d.photos.isEmpty) Hint(t('none')),
        if (d.photos.isNotEmpty)
          GridView.count(
            crossAxisCount: 3,
            mainAxisSpacing: 8,
            crossAxisSpacing: 8,
            childAspectRatio: 0.85,
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            children: [for (final p in d.photos) _photo(p)],
          ),
      ],
    );
  }

  Widget _photo(Photo p) {
    final label = '${t('stage.${p.stage}')} · ${p.id}';
    return FutureBuilder(
      future: _photos[p.id] ??= Api.instance.bytes('/photos/${p.id}'),
      builder: (context, s) {
        if (s.hasError) {
          return TextButton(onPressed: () => setState(() => _photos.remove(p.id)), child: Text(t('mobile.retry')));
        }
        if (!s.hasData) return const Center(child: CircularProgressIndicator());
        return InkWell(
          onTap: () => Navigator.push(
            context,
            MaterialPageRoute<void>(
              builder: (_) => Scaffold(
                appBar: AppBar(title: Text(label)),
                body: InteractiveViewer(
                  maxScale: 8,
                  child: Center(child: Image.memory(s.data!, semanticLabel: label)),
                ),
              ),
            ),
          ),
          child: Column(
            children: [
              Expanded(
                child: Image.memory(s.data!, cacheWidth: 360, fit: BoxFit.cover, width: double.infinity, excludeFromSemantics: true),
              ),
              Text(label, style: const TextStyle(fontSize: 13)),
            ],
          ),
        );
      },
    );
  }

  Widget _next(OrderDetail d) {
    final o = d.order;
    final advance = d.may('advance') && _steps.contains(d.nextTo);
    // Saving the record happens together with the step, so only what else is missing blocks the button.
    final complete = _faultCode != null && _cause.text.trim().isNotEmpty && _action.text.trim().isNotEmpty;
    final blocked = d.blocked == 'needs_record' && _dirty && complete ? gapAfterRecord(d) : d.blocked;
    final label = t(o.status == 'quote' && d.nextTo == 'repair' ? 'to.repairFromQuote' : 'to.${d.nextTo}');
    return Section(
      title: t('order.next'),
      marked: true,
      children: [
        if (d.may('set_quote')) ...[
          TextField(
            controller: _quote,
            keyboardType: const TextInputType.numberWithOptions(decimal: true),
            decoration: InputDecoration(labelText: '${t('field.amount')} (${currencyOf(o.number)})'),
          ),
          OutlinedButton(onPressed: busy ? null : _setQuote, child: Text(t('order.setQuote'))),
        ],
        if (advance) FilledButton(onPressed: busy || blocked.isNotEmpty ? null : () => _act('advance'), child: Text(label)),
        if (advance && blocked.isNotEmpty) Hint(codeText(blocked)),
        if (d.may('decline')) OutlinedButton(onPressed: busy ? null : () => _act('decline'), child: Text(t('act.decline'))),
        if (!advance && !d.may('decline') && !d.may('set_quote')) Hint(t('mobile.office')),
      ],
    );
  }

  Widget _history(OrderDetail d) => Section(
    title: t('order.history'),
    children: [
      for (final e in d.events)
        Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              t('act.${e.action}') + (e.to != null && e.to != e.from ? ': ${t('status.${e.to}')}' : ''),
              style: const TextStyle(fontWeight: FontWeight.w600),
            ),
            Hint([dateTime(e.at), ?e.user].join(' · ')),
            if (e.note.isNotEmpty && e.action != 'set_quote') Text(e.note),
          ],
        ),
    ],
  );
}
