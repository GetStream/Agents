import 'package:flutter/material.dart' show Icons;
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/library/support/openui_icon_map.dart';

const _generic = Icons.circle_outlined;

void main() {
  group('openUIIconOf', () {
    test('finds a name in any case with spaces around it', () {
      expect(openUIIconOf('  Arrow-Right '), Icons.arrow_forward_rounded);
    });

    test('drops the numeric parts of a name, and then its last parts one at a time', () {
      expect(openUIIconOf('trash-2-big'), Icons.delete_rounded);
      expect(openUIIconOf('arrow-up-right-big-thing'), Icons.north_east_rounded);
    });

    test('finds the icons of names that mean the opposite of a shorter one', () {
      expect(openUIIconOf('lock-open'), Icons.lock_open_rounded);
      expect(openUIIconOf('eye-off'), Icons.visibility_off_rounded);
      expect(openUIIconOf('mic-off'), Icons.mic_off_rounded);
      expect(openUIIconOf('video-off'), Icons.videocam_off_rounded);
      expect(openUIIconOf('phone-off'), Icons.phone_disabled_rounded);
      expect(openUIIconOf('bell-off'), Icons.notifications_off_rounded);
      expect(openUIIconOf('folder-open'), Icons.folder_open_rounded);
    });

    test('draws no shorter icon for a name with an off, open, x or minus part', () {
      expect(openUIIconOf('lock-keyhole-off'), _generic);
      expect(openUIIconOf('user-open'), _generic);
      expect(openUIIconOf('trash-x'), _generic);
      expect(openUIIconOf('user-circle-minus'), _generic);
      expect(openUIIconOf('lock-keyhole-off', 'security'), Icons.shield_rounded);
    });

    test('finds the icon of a category when the name finds none, and a generic one for an unknown category', () {
      expect(openUIIconOf('zzz', 'Mail'), Icons.mail_rounded);
      expect(openUIIconOf('zzz', 'nope'), _generic);
      expect(openUIIconOf('zzz'), _generic);
    });

    test('finds an icon for the category of every one of the categories', () {
      const categories = [
        'accessibility',
        'account',
        'animals',
        'arrows',
        'brands',
        'buildings',
        'charts',
        'communication',
        'connectivity',
        'cursors',
        'design',
        'development',
        'devices',
        'emoji',
        'files',
        'finance',
        'food-beverage',
        'gaming',
        'home',
        'layout',
        'mail',
        'math',
        'medical',
        'multimedia',
        'nature',
        'navigation',
        'notifications',
        'people',
        'photography',
        'science',
        'seasons',
        'security',
        'shapes',
        'shopping',
        'social',
        'sports',
        'sustainability',
        'text',
        'time',
        'tools',
        'transportation',
        'travel',
        'weather',
      ];
      for (final category in categories) {
        expect(openUIIconOf('zzz', category), isNot(_generic), reason: category);
      }
    });

    test("maps Lucide names to Material's icons as Android does", () {
      expect(openUIIconOf('paperclip'), Icons.attach_file_rounded);
      expect(openUIIconOf('sun'), Icons.wb_sunny_rounded);
      expect(openUIIconOf('moon'), Icons.dark_mode_rounded);
      expect(openUIIconOf('chart-line'), Icons.show_chart_rounded);
      expect(openUIIconOf('chart-pie'), Icons.pie_chart_rounded);
      expect(openUIIconOf('door-open'), Icons.door_front_door_rounded);
      expect(openUIIconOf('plane'), Icons.flight_rounded);
    });

    test('looks no further than a name of 64 characters', () {
      expect(openUIIconOf('check-${'x' * 70}'), _generic);
    });
  });

  group('openUIIconLabel', () {
    test('reads the name without its numeric parts', () {
      expect(openUIIconLabel('Trash-2'), 'trash');
      expect(openUIIconLabel('arrow_up.right'), 'arrow up right');
    });

    test('has no label when nothing is left', () {
      expect(openUIIconLabel('2'), isNull);
      expect(openUIIconLabel(''), isNull);
    });
  });
}
