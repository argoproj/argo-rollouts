import * as moment from 'moment';
import {formatTimestamp} from './utils';

const inputFormat = 'YYYY-MM-DD HH:mm:ss Z z';

// Build the input from the local clock so the expected output does not depend on the machine's timezone.
const localInput = (hour: number, minute: number, second: number) => moment({year: 2026, month: 11, day: 3, hour, minute, second}).format(inputFormat);

describe('formatTimestamp()', () => {
    test.each([
        ['afternoon time on a 24-hour clock', localInput(13, 38, 16), 'Dec 3 2026 at 13:38:16'],
        ['morning time', localInput(1, 38, 16), 'Dec 3 2026 at 01:38:16'],
        ['midnight', localInput(0, 5, 9), 'Dec 3 2026 at 00:05:09'],
        ['noon', localInput(12, 0, 0), 'Dec 3 2026 at 12:00:00'],
        ['creationTimestamp from the API', JSON.stringify(moment({year: 2026, month: 11, day: 3, hour: 13, minute: 38, second: 16}).utc().format()), 'Dec 3 2026 at 13:38:16'],
        ['empty string', '', 'Never'],
        ['unparseable value', 'not a date', 'Never'],
    ])('for %s', (_label, input, expected) => {
        expect(formatTimestamp(input)).toBe(expected);
    });
});
