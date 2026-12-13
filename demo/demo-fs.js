/* Dateisystem im Arbeitsspeicher für die Online-Demo.
   Go (GOOS=js) erwartet ein Node-artiges »fs«-Objekt mit Rückruf-Funktionen (siehe $GOROOT/src/syscall/fs_js.go).
   Hier liegt alles nur im Speicher des Browser-Tabs: Datenbestand, Sicherungen, PDFs. Nichts wird übertragen
   oder dauerhaft gespeichert; beim Neuladen beginnt die Demo von vorn. Muss vor wasm_exec.js geladen werden. */
(function () {
  'use strict';
  const S_IFDIR = 0o040000, S_IFREG = 0o100000;
  const C = { O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 };
  const knoten = new Map([['/', { dir: true, mtime: Date.now() }]]); // Pfad → { dir, daten, mtime }
  const offen = new Map(); // fd → { pfad, flags, pos }
  let naechsterFd = 10, inode = 1;
  const inodes = new WeakMap();

  const fehler = (code) => { const e = new Error(code); e.code = code; return e; };
  const norm = (p) => {
    const teile = [];
    for (const t of String(p).split('/')) {
      if (t === '' || t === '.') continue;
      if (t === '..') teile.pop(); else teile.push(t);
    }
    return '/' + teile.join('/');
  };
  const eltern = (p) => (p === '/' ? '/' : norm(p.slice(0, p.lastIndexOf('/')) || '/'));
  const stat = (k) => {
    if (!inodes.has(k)) inodes.set(k, inode++);
    const groesse = k.dir ? 0 : k.daten.length;
    return {
      dev: 1, ino: inodes.get(k), mode: (k.dir ? S_IFDIR | 0o755 : S_IFREG | 0o644), nlink: 1, uid: 0, gid: 0, rdev: 0,
      size: groesse, blksize: 4096, blocks: Math.ceil(groesse / 512), atimeMs: k.mtime, mtimeMs: k.mtime, ctimeMs: k.mtime,
      isDirectory: () => !!k.dir, isFile: () => !k.dir, isSymbolicLink: () => false,
    };
  };
  const holen = (p) => knoten.get(norm(p));
  const ausgabe = { 1: '', 2: '' };
  const konsole = (fd, buf) => {
    ausgabe[fd] += new TextDecoder().decode(buf);
    const nl = ausgabe[fd].lastIndexOf('\n');
    if (nl !== -1) {
      (fd === 2 ? console.warn : console.log)(ausgabe[fd].slice(0, nl));
      ausgabe[fd] = ausgabe[fd].slice(nl + 1);
    }
    return buf.length;
  };
  // Rückruf asynchron aufrufen: Go wartet darauf in einem eigenen Goroutine
  const fertig = (cb, err, wert) => setTimeout(() => cb(err || null, wert), 0);
  const versuch = (cb, f) => { try { fertig(cb, null, f()); } catch (e) { fertig(cb, e.code ? e : fehler('EIO')); } };

  const fs = {
    constants: C,
    writeSync(fd, buf) { return konsole(fd, buf); },
    write(fd, buf, offset, length, position, cb) {
      versuch(cb, () => {
        const teil = buf.subarray(offset, offset + length);
        if (fd === 1 || fd === 2) return konsole(fd, teil);
        const f = offen.get(fd);
        if (!f) throw fehler('EBADF');
        const k = holen(f.pfad);
        if (!k || k.dir) throw fehler('EBADF');
        let pos = position === null || position === undefined ? f.pos : position;
        if (f.flags & C.O_APPEND) pos = k.daten.length;
        const ende = pos + teil.length;
        if (ende > k.daten.length) {
          const neu = new Uint8Array(Math.max(ende, k.daten.length * 2));
          neu.set(k.daten);
          k.daten = neu.subarray(0, ende);
        }
        k.daten.set(teil, pos);
        k.mtime = Date.now();
        if (position === null || position === undefined) f.pos = ende;
        return teil.length;
      });
    },
    read(fd, buf, offset, length, position, cb) {
      versuch(cb, () => {
        const f = offen.get(fd);
        if (!f) throw fehler('EBADF');
        const k = holen(f.pfad);
        if (!k) throw fehler('EBADF');
        if (k.dir) throw fehler('EISDIR');
        const pos = position === null || position === undefined ? f.pos : position;
        const n = Math.max(0, Math.min(length, k.daten.length - pos));
        buf.set(k.daten.subarray(pos, pos + n), offset);
        if (position === null || position === undefined) f.pos = pos + n;
        return n;
      });
    },
    open(pfad, flags, mode, cb) {
      versuch(cb, () => {
        const p = norm(pfad);
        let k = knoten.get(p);
        if (k) {
          if ((flags & C.O_CREAT) && (flags & C.O_EXCL)) throw fehler('EEXIST');
          if (k.dir && (flags & (C.O_WRONLY | C.O_RDWR))) throw fehler('EISDIR');
          if ((flags & C.O_DIRECTORY) && !k.dir) throw fehler('ENOTDIR');
          if ((flags & C.O_TRUNC) && !k.dir) { k.daten = new Uint8Array(0); k.mtime = Date.now(); }
        } else {
          if (!(flags & C.O_CREAT)) throw fehler('ENOENT');
          const e = knoten.get(eltern(p));
          if (!e) throw fehler('ENOENT');
          if (!e.dir) throw fehler('ENOTDIR');
          k = { dir: false, daten: new Uint8Array(0), mtime: Date.now() };
          knoten.set(p, k);
        }
        const fd = naechsterFd++;
        offen.set(fd, { pfad: p, flags, pos: 0 });
        return fd;
      });
    },
    close(fd, cb) { versuch(cb, () => { offen.delete(fd); }); },
    fsync(fd, cb) { fertig(cb); },
    fstat(fd, cb) {
      versuch(cb, () => {
        const f = offen.get(fd);
        const k = f && holen(f.pfad);
        if (!k) throw fehler('EBADF');
        return stat(k);
      });
    },
    stat(pfad, cb) { versuch(cb, () => { const k = holen(pfad); if (!k) throw fehler('ENOENT'); return stat(k); }); },
    lstat(pfad, cb) { this.stat(pfad, cb); },
    mkdir(pfad, perm, cb) {
      versuch(cb, () => {
        const p = norm(pfad);
        if (knoten.has(p)) throw fehler('EEXIST');
        const e = knoten.get(eltern(p));
        if (!e) throw fehler('ENOENT');
        if (!e.dir) throw fehler('ENOTDIR');
        knoten.set(p, { dir: true, mtime: Date.now() });
      });
    },
    readdir(pfad, cb) {
      versuch(cb, () => {
        const p = norm(pfad);
        const k = knoten.get(p);
        if (!k) throw fehler('ENOENT');
        if (!k.dir) throw fehler('ENOTDIR');
        const vorn = p === '/' ? '/' : p + '/';
        const namen = [];
        for (const q of knoten.keys()) {
          if (q !== p && q.startsWith(vorn) && !q.slice(vorn.length).includes('/')) namen.push(q.slice(vorn.length));
        }
        return namen.sort();
      });
    },
    rename(von, nach, cb) {
      versuch(cb, () => {
        const a = norm(von), b = norm(nach);
        const k = knoten.get(a);
        if (!k) throw fehler('ENOENT');
        if (!knoten.get(eltern(b))) throw fehler('ENOENT');
        const ziel = knoten.get(b);
        if (ziel && ziel.dir && !k.dir) throw fehler('EISDIR');
        if (a === b) return;
        const verschieben = [[a, k]];
        if (k.dir) for (const [q, x] of knoten) if (q.startsWith(a + '/')) verschieben.push([q, x]);
        for (const [q] of verschieben) knoten.delete(q);
        for (const [q, x] of verschieben) knoten.set(b + q.slice(a.length), x);
        for (const f of offen.values()) if (f.pfad === a || f.pfad.startsWith(a + '/')) f.pfad = b + f.pfad.slice(a.length);
      });
    },
    unlink(pfad, cb) {
      versuch(cb, () => {
        const p = norm(pfad), k = knoten.get(p);
        if (!k) throw fehler('ENOENT');
        if (k.dir) throw fehler('EISDIR');
        knoten.delete(p);
      });
    },
    rmdir(pfad, cb) {
      versuch(cb, () => {
        const p = norm(pfad), k = knoten.get(p);
        if (!k) throw fehler('ENOENT');
        if (!k.dir) throw fehler('ENOTDIR');
        for (const q of knoten.keys()) if (q.startsWith(p + '/')) throw fehler('ENOTEMPTY');
        knoten.delete(p);
      });
    },
    ftruncate(fd, laenge, cb) {
      versuch(cb, () => {
        const f = offen.get(fd), k = f && holen(f.pfad);
        if (!k || k.dir) throw fehler('EBADF');
        const neu = new Uint8Array(laenge);
        neu.set(k.daten.subarray(0, Math.min(laenge, k.daten.length)));
        k.daten = neu;
      });
    },
    truncate(pfad, laenge, cb) {
      versuch(cb, () => {
        const k = holen(pfad);
        if (!k) throw fehler('ENOENT');
        if (k.dir) throw fehler('EISDIR');
        const neu = new Uint8Array(laenge);
        neu.set(k.daten.subarray(0, Math.min(laenge, k.daten.length)));
        k.daten = neu;
      });
    },
    utimes(pfad, atime, mtime, cb) { versuch(cb, () => { const k = holen(pfad); if (!k) throw fehler('ENOENT'); k.mtime = mtime * 1000; }); },
    chmod(pfad, mode, cb) { versuch(cb, () => { if (!holen(pfad)) throw fehler('ENOENT'); }); },
    fchmod(fd, mode, cb) { fertig(cb); },
    chown(pfad, uid, gid, cb) { fertig(cb); },
    fchown(fd, uid, gid, cb) { fertig(cb); },
    lchown(pfad, uid, gid, cb) { fertig(cb); },
    link(pfad, ziel, cb) { fertig(cb, fehler('ENOSYS')); },
    symlink(pfad, ziel, cb) { fertig(cb, fehler('ENOSYS')); },
    readlink(pfad, cb) { fertig(cb, fehler('EINVAL')); },
  };
  globalThis.fs = fs;
})();
