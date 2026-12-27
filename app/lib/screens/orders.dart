import 'package:material_ui/material_ui.dart';

import '../api.dart';
import '../models.dart';
import '../session.dart';
import '../texts.dart';
import '../ui.dart';
import 'order.dart';
import 'sign_in.dart';

/// The orders the server lets this person see: for a technician, their own.
class OrdersScreen extends StatefulWidget {
  const OrdersScreen({super.key});

  @override
  State<OrdersScreen> createState() => _OrdersScreenState();
}

class _OrdersScreenState extends State<OrdersScreen> with Task {
  final _q = TextEditingController();
  String _status = 'open';
  int _page = 0;
  int? _total;
  List<Order> _orders = [];

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  Future<void> _load({bool more = false}) => run(() async {
    final page = more ? _page + 1 : 1;
    final query = Uri(queryParameters: {'status': _status, 'q': _q.text, 'page': '$page'}).query;
    final out = await Api.instance.get('/orders?$query') as Json;
    final items = (out['items'] as List).cast<Json>().map(Order.new);
    _page = page;
    _total = out['total'] as int;
    // A new order may have shifted the pages, so the same one can come twice.
    _orders = {
      for (final o in [if (more) ..._orders, ...items]) o.id: o,
    }.values.toList();
  });

  Future<void> _open(Order o) async {
    await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => OrderScreen(o.id)));
    if (mounted) await _load();
  }

  void _go(Widget screen) => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => screen));

  Future<void> _signOut() async {
    try {
      await Api.instance.signOut();
    } on ApiError {
      // The token is gone from this phone in any case.
    }
    Session.instance.clear();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: Text(t('mobile.mine')),
      actions: [
        PopupMenuButton<void Function()>(
          tooltip: t('mobile.menu'),
          onSelected: (f) => f(),
          itemBuilder: (_) => [
            PopupMenuItem(enabled: false, child: Text(Session.instance.me?.name ?? '')),
            PopupMenuItem(value: () => _go(const PasswordScreen()), child: Text(t('password_.title'))),
            PopupMenuItem(value: () => _go(const TwoStepScreen()), child: Text(t('twoStep.title'))),
            PopupMenuItem(value: Texts.instance.toggle, child: Text(t('switch'))),
            PopupMenuItem(value: _signOut, child: Text(t('logout'))),
          ],
        ),
      ],
    ),
    body: RefreshIndicator(
      onRefresh: _load,
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 720),
          child: ListView(
            padding: const EdgeInsets.all(12),
            physics: const AlwaysScrollableScrollPhysics(),
            children: [
              TextField(
                controller: _q,
                textInputAction: TextInputAction.search,
                onSubmitted: (_) => _load(),
                decoration: InputDecoration(
                  labelText: t('order.search'),
                  suffixIcon: IconButton(icon: const Icon(Icons.search), tooltip: t('search'), onPressed: _load),
                ),
              ),
              const SizedBox(height: 10),
              SegmentedButton<String>(
                showSelectedIcon: false,
                segments: [
                  ButtonSegment(value: 'open', label: Text(t('status.open'))),
                  ButtonSegment(value: '', label: Text(t('all'))),
                ],
                selected: {_status},
                onSelectionChanged: busy
                    ? null
                    : (s) {
                        _status = s.first;
                        _load();
                      },
              ),
              const SizedBox(height: 10),
              if (busy) const LinearProgressIndicator() else const SizedBox(height: 4),
              if (error.isNotEmpty) ...[Notice(error, bad: true), TextButton(onPressed: _load, child: Text(t('mobile.retry')))],
              const SizedBox(height: 8),
              for (final o in _orders) _card(o),
              if (_total == 0 && !busy)
                Padding(
                  padding: const EdgeInsets.all(32),
                  child: Center(child: Hint(t('none'))),
                ),
              if (_orders.length < (_total ?? 0)) OutlinedButton(onPressed: busy ? null : () => _load(more: true), child: Text(t('mobile.more'))),
            ],
          ),
        ),
      ),
    ),
  );

  Widget _card(Order o) {
    final product = Session.instance.product(o.productId);
    return Card(
      color: Colors.white,
      child: InkWell(
        borderRadius: BorderRadius.circular(12),
        onTap: () => _open(o),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: 4,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(o.number, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                  ),
                  Tag.status(o.status),
                ],
              ),
              Text('${product == null ? '-' : pick(product.name, product.nameEn)} · ${t('mode.${o.mode}')}'),
              Text(o.fault, maxLines: 2, overflow: TextOverflow.ellipsis),
              if (o.customer case final c?) Hint([c.name, if (c.address.isNotEmpty) c.address].join(' · ')),
            ],
          ),
        ),
      ),
    );
  }
}
