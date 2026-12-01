(function () {
    "use strict";
    const {Number, String, BigInt} = globalThis;
    const apply = Reflect.apply;
    const nativeParse = JSON.parse;
    const nativeStringify = JSON.stringify;
    const rawJSON = JSON.rawJSON;
    const isRawJSON = JSON.isRawJSON;
    const numberValue = Function.call.bind(Number.prototype.valueOf);
    const stringValue = Function.call.bind(String.prototype.valueOf);
    const booleanValue = Function.call.bind(Boolean.prototype.valueOf);
    const bigintValue = Function.call.bind(BigInt.prototype.valueOf);

    function unbox(value, method) {
        try { return method(value); } catch (_) { return value; }
    }

    function parse(text, reviver) {
        text = `${text}`;
        // Validate structure with neutral numbers. Goja's float decoder rejects
        // valid JSON numbers outside the float range before we can preserve them.
        const number = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/;
        const validation = text.replace(/"(?:[^"\\]|\\[\s\S])*"|[^\s{}\[\],:"]+/g,
            token => number.test(token) ? "0" : token);
        nativeParse(validation);
        let position = 0;
        function space() {
            while (/\s/.test(text[position] || "x")) position++;
        }
        function string() {
            position++;
            let result = "";
            let start = position;
            while (text[position] !== '"') {
                if (text[position] === "\\") {
                    result += text.slice(start, position++);
                    const escape = text[position++];
                    if (escape === "u") {
                        // Goja's native parser replaces unpaired escaped surrogates.
                        // Preserve JavaScript's UTF-16 code units instead.
                        result += String.fromCharCode(parseInt(text.slice(position, position + 4), 16));
                        position += 4;
                    } else {
                        result += { '"': '"', "\\": "\\", "/": "/", b: "\b", f: "\f", n: "\n", r: "\r", t: "\t" }[escape];
                    }
                    start = position;
                } else position++;
            }
            result += text.slice(start, position++);
            return result;
        }
        function value() {
            space();
            const character = text[position];
            if (character === '"') return string();
            if (character === "[" || character === "{") {
                position++;
                const array = character === "[";
                const result = array ? [] : {};
                space();
                while (text[position] !== (array ? "]" : "}")) {
                    const key = array ? String(result.length) : string();
                    if (!array) { space(); position++; }
                    const item = value();
                    Object.defineProperty(result, key, {
                        value: item, writable: true, enumerable: true, configurable: true
                    });
                    space();
                    if (text[position] !== ",") break;
                    position++;
                    space();
                }
                position++;
                return result;
            }
            const start = position;
            while (position < text.length && !/[\s,}\]]/.test(text[position])) position++;
            const token = text.slice(start, position);
            if (/^-?\d+$/.test(token)) {
                const integer = BigInt(token);
                if (integer > 9007199254740991n || integer < -9007199254740991n) return integer;
            }
            return number.test(token) ? Number(token) : nativeParse(token);
        }
        const result = value();
        if (typeof reviver !== "function") return result;
        function revive(holder, key) {
            const current = holder[key];
            if (current !== null && typeof current === "object") {
                const keys = Array.isArray(current)
                    ? Array.from({length: current.length}, (_, index) => String(index))
                    : Object.keys(current);
                for (const child of keys) {
                    const replacement = revive(current, child);
                    if (replacement === undefined) Reflect.deleteProperty(current, child);
                    else Reflect.defineProperty(current, child, {
                        value: replacement, writable: true, enumerable: true, configurable: true
                    });
                }
            }
            return apply(reviver, holder, [key, current]);
        }
        return revive({"": result}, "");
    }

    function stringify(value, replacer, space) {
        let properties;
        if (Array.isArray(replacer)) {
            properties = [];
            const suppliedLength = +replacer.length;
            const length = suppliedLength > 0 ? Math.min(Math.floor(suppliedLength), 9007199254740991) : 0;
            for (let index = 0; index < length; index++) {
                let item = replacer[index];
                if (item !== null && typeof item === "object" &&
                    (unbox(item, numberValue) !== item || unbox(item, stringValue) !== item)) {
                    item = String(item);
                }
                if (typeof item === "string" || typeof item === "number") {
                    item = String(item);
                    if (!properties.includes(item)) properties.push(item);
                }
            }
        }
        const facades = new WeakMap();
        return nativeStringify(value, function (key, item) {
            if (typeof replacer === "function") item = apply(replacer, this, [key, item]);
            if (item !== null && typeof item === "object") item = unbox(item, bigintValue);
            if (typeof item === "bigint") return rawJSON(String(item));
            if (!properties || item === null || typeof item !== "object" || Array.isArray(item) || isRawJSON(item)) {
                return item;
            }
            // Native stringify still owns traversal and cycle detection. A stable facade
            // exposes the replacer list in its declared order, including inherited keys.
            if (unbox(item, numberValue) !== item || unbox(item, stringValue) !== item || unbox(item, booleanValue) !== item) return item;
            if (!facades.has(item)) {
                facades.set(item, new Proxy({}, {
                    ownKeys() { return properties; },
                    getOwnPropertyDescriptor() { return {enumerable: true, configurable: true}; },
                    get(target, name) { return item[name]; }
                }));
            }
            return facades.get(item);
        }, space);
    }

    function validate(value, ancestors) {
        if (value === undefined || value === null) return value;
        switch (typeof value) {
            case "string": case "boolean": case "bigint": return value;
            case "number":
                if (Number.isFinite(value)) return value;
                throw new TypeError("Recipe data must contain finite numbers");
            case "object": break;
            default: throw new TypeError("Recipe data contains an unsupported value");
        }
        const prototype = Object.getPrototypeOf(value);
        if (!Array.isArray(value) && prototype !== Object.prototype && prototype !== null) {
            throw new TypeError("Recipe data must contain plain objects and arrays");
        }
        if (isRawJSON(value)) throw new TypeError("Recipe data cannot contain raw JSON objects");
        if (ancestors.has(value)) throw new TypeError("Recipe data cannot contain cycles");
        ancestors.add(value);
        const result = Array.isArray(value) ? [] : Object.create(null);
        if (Array.isArray(value)) {
            const length = value.length;
            for (let index = 0; index < length; index++) result.push(validate(value[index], ancestors));
        } else {
            for (const key of Object.keys(value)) result[key] = validate(value[key], ancestors);
        }
        ancestors.delete(value);
        return result;
    }

    function encode(value) {
        if (typeof value === "bigint") return `${value}`;
        if (value === null || typeof value !== "object") return nativeStringify(value);
        let result = "";
        if (Array.isArray(value)) {
            for (let index = 0; index < value.length; index++) {
                if (index) result += ",";
                result += value[index] === undefined ? "null" : encode(value[index]);
            }
            return "[" + result + "]";
        }
        for (const key of Object.keys(value)) {
            if (value[key] === undefined) continue;
            if (result) result += ",";
            result += nativeStringify(key) + ":" + encode(value[key]);
        }
        return "{" + result + "}";
    }

    Object.defineProperties(JSON, {
        parse: {value: parse, writable: true, configurable: true},
        stringify: {value: stringify, writable: true, configurable: true}
    });
    return Object.freeze({
        parse(text) {
            const result = parse(text);
            validate(result, new Set());
            return result;
        },
        stringify(value) {
            // The validated clone must never invoke user-defined toJSON hooks.
            return encode(validate(value, new Set()));
        }
    });
})()
