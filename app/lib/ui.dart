import 'package:material_ui/material_ui.dart';

import 'api.dart';
import 'texts.dart';

const brand = Color(0xff0b5c6b);
const soft = Color(0xff4a5753);
const line = Color(0xffd5dbd9);

ThemeData theme() {
  final shape = RoundedRectangleBorder(borderRadius: BorderRadius.circular(6));
  return ThemeData(
    colorScheme: ColorScheme.fromSeed(seedColor: brand, primary: brand, surface: const Color(0xfff0f3f2)),
    scaffoldBackgroundColor: const Color(0xfff0f3f2),
    appBarTheme: const AppBarTheme(backgroundColor: Color(0xff12312f), foregroundColor: Colors.white),
    inputDecorationTheme: const InputDecorationTheme(filled: true, fillColor: Colors.white, border: OutlineInputBorder()),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(minimumSize: const Size(64, 48), shape: shape),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(minimumSize: const Size(64, 48), shape: shape, backgroundColor: Colors.white),
    ),
  );
}

/// Runs one action at a time and keeps the message to show when it fails.
mixin Task<T extends StatefulWidget> on State<T> {
  bool busy = false;
  String error = '';

  Future<bool> run(Future<void> Function() action, {Future<void> Function()? onStale}) async {
    if (busy) return false;
    setState(() {
      busy = true;
      error = '';
    });
    try {
      await action();
      return true;
    } catch (e) {
      if (e is! ApiError) debugPrint('$e');
      if (e is ApiError && e.code == 'stale' && onStale != null) {
        try {
          await onStale();
        } on ApiError {
          // The first message is the one that matters.
        }
      }
      if (mounted) setState(() => error = errorText(e));
      return false;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }
}

class Section extends StatelessWidget {
  const Section({super.key, required this.children, this.title, this.marked = false});
  final String? title;
  final List<Widget> children;
  final bool marked;

  @override
  Widget build(BuildContext context) => Container(
    margin: const EdgeInsets.only(bottom: 14),
    padding: const EdgeInsets.all(16),
    decoration: BoxDecoration(
      color: Colors.white,
      borderRadius: BorderRadius.circular(8),
      border: Border.all(color: marked ? brand : line, width: marked ? 2 : 1),
    ),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 12,
      children: [
        if (title != null)
          Semantics(
            header: true,
            child: Text(title!, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600)),
          ),
        ...children,
      ],
    ),
  );
}

class Hint extends StatelessWidget {
  const Hint(this.text, {super.key});
  final String text;

  @override
  Widget build(BuildContext context) => Text(text, style: const TextStyle(color: soft));
}

/// A coloured message: a problem, or something to know.
class Notice extends StatelessWidget {
  const Notice(this.text, {super.key, this.bad = false});
  final String text;
  final bool bad;

  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    child: Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(color: Color(bad ? 0xfffbe3df : 0xffdce9f7), borderRadius: BorderRadius.circular(6)),
      child: Text(text, style: TextStyle(color: Color(bad ? 0xff8a1f11 : 0xff12406f))),
    ),
  );
}

class Tag extends StatelessWidget {
  const Tag(this.text, {super.key, this.tone = ''});

  Tag.status(String status, {super.key}) : text = t('status.$status'), tone = _tones[status] ?? '';

  final String text;
  final String tone;
  static const _tones = {
    'assigned': 'wait',
    'received': 'wait',
    'quote': 'wait',
    'repair': 'busy',
    'transit': 'busy',
    'qc': 'busy',
    'done': 'good',
    'shipped': 'good',
  };

  @override
  Widget build(BuildContext context) {
    final (back, ink) = switch (tone) {
      'wait' => (0xffffe9c7, 0xff6b3d00),
      'busy' => (0xffdce9f7, 0xff12406f),
      'good' => (0xffddefe6, 0xff14532f),
      _ => (0xffe6eae9, 0xff35413e),
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
      decoration: BoxDecoration(color: Color(back), borderRadius: BorderRadius.circular(4)),
      child: Text(
        text,
        style: TextStyle(color: Color(ink), fontWeight: FontWeight.w600),
      ),
    );
  }
}

/// A label with its value below.
class Fact extends StatelessWidget {
  const Fact(this.label, this.value, {super.key});
  final String label;
  final String value;

  @override
  Widget build(BuildContext context) => MergeSemantics(
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: const TextStyle(fontSize: 13, color: soft)),
        Text(value, style: const TextStyle(fontSize: 16)),
      ],
    ),
  );
}
